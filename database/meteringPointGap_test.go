package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"at.ourproject/vfeeg-backend/model"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jjeffery/civil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// platform#310: a metering point that is set ACTIVE again at the same member leaves its gap (inactivesince + 1 to the
// day before the new start) in base.meteringpoint_gap; the report skips it instead of counting L0.
func TestMeteringPointGapRecorded(t *testing.T) {
	ctx := context.Background()
	db, err := GetTestDB(ctx, testDB)
	require.NoError(t, err)

	const tenant = "TE000310"
	const (
		pid    = "c3100000-0000-0000-0000-000000000001"
		other  = "c3100000-0000-0000-0000-000000000002"
		meter  = "AT0030000000000000000000000310001"
		moved  = "AT0030000000000000000000000310002"
		never  = "AT0030000000000000000000000310003"
		synced = "AT0030000000000000000000000310004"
	)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		_, err := testDB.DbInstance.Exec(q, args...)
		require.NoError(t, err)
	}
	cleanup := func() { exec(`DELETE FROM base.participant WHERE id IN ($1, $2)`, pid, other) } // cascades to meters and gaps
	cleanup()
	t.Cleanup(cleanup)
	for _, p := range []string{pid, other} {
		exec(`INSERT INTO base.participant (id, tenant, firstname, lastname, status, "createdBy", "lastModifiedBy")
			VALUES ($1, $2, 'Gap', 'Test', 'ACTIVE', 'test', 'test')`, p, tenant)
	}
	insert := func(meterId, participant, status string, inactiveSince interface{}, flag model.ProcessFlag) {
		exec(`INSERT INTO base.meteringpoint (metering_point_id, participant_id, tenant, direction, status, process_state,
			"modifiedAt", "modifiedBy", "registeredSince", activesince, inactivesince, flag)
			VALUES ($1, $2, $3, 'CONSUMPTION', $4, 'INACTIVE', now(), 'test', '2026-01-01', '2026-01-01', $5, $6)`,
			meterId, participant, tenant, status, inactiveSince, flag)
		exec(`INSERT INTO base.metering_partition_factor (metering_point_id, participant_id, tenant, "partFact", "createdBy")
			VALUES ($1, $2, $3, 100, 'test')`, meterId, participant, tenant)
	}
	inactivate := func(meterId string, day string) {
		exec(`UPDATE base.meteringpoint SET status = 'INACTIVE', process_state = 'INACTIVE', inactivesince = $2
			WHERE metering_point_id = $1 AND flag = 1`, meterId, day)
	}
	gaps := func(meterId string) []string {
		t.Helper()
		var out []string
		require.NoError(t, testDB.DbInstance.Select(&out, `SELECT to_char(gap_from, 'YYYY-MM-DD') || '..' || to_char(gap_to, 'YYYY-MM-DD')
			FROM base.meteringpoint_gap WHERE tenant = $1 AND metering_point_id = $2 ORDER BY gap_from`, tenant, meterId))
		return out
	}
	activate := func(meterId string, day civil.Date) {
		t.Helper()
		require.NoError(t, db.MeteringPointsSetStatus(ctx, tenant, model.ACTIVE, nil, []string{meterId}, &day, nil))
	}
	insert(meter, pid, "INACTIVE", "2026-10-11", model.F_ASSIGNED)

	t.Run("activation on inactivesince + 1 leaves no gap", func(t *testing.T) {
		activate(meter, civil.DateFor(2026, 10, 12))
		assert.Empty(t, gaps(meter))
		inactivate(meter, "2026-10-11")
	})
	t.Run("a later activation leaves the gap, inactivesince is reset", func(t *testing.T) {
		activate(meter, civil.DateFor(2026, 11, 1))
		assert.Equal(t, []string{"2026-10-12..2026-10-31"}, gaps(meter))
		var inactive string
		require.NoError(t, testDB.DbInstance.Get(&inactive, `SELECT to_char(inactivesince, 'YYYY-MM-DD') FROM base.meteringpoint
			WHERE metering_point_id = $1 AND flag = 1`, meter))
		assert.Equal(t, "2999-12-31", inactive)
	})
	t.Run("an activation of an active entry changes nothing", func(t *testing.T) {
		activate(meter, civil.DateFor(2026, 12, 1))
		assert.Equal(t, []string{"2026-10-12..2026-10-31"}, gaps(meter))
	})
	t.Run("the same reactivation again does not duplicate the gap", func(t *testing.T) {
		inactivate(meter, "2026-10-11")
		activate(meter, civil.DateFor(2026, 11, 1))
		assert.Equal(t, []string{"2026-10-12..2026-10-31"}, gaps(meter))
	})
	t.Run("the last activation wins for the same start of the gap", func(t *testing.T) {
		inactivate(meter, "2026-10-11")
		activate(meter, civil.DateFor(2026, 11, 5))
		assert.Equal(t, []string{"2026-10-12..2026-11-04"}, gaps(meter), "second end replaces the first")
		inactivate(meter, "2026-10-11")
		activate(meter, civil.DateFor(2026, 11, 1))
		assert.Equal(t, []string{"2026-10-12..2026-10-31"}, gaps(meter))
	})
	t.Run("each reactivation has its own gap, ascending", func(t *testing.T) {
		inactivate(meter, "2026-12-09")
		activate(meter, civil.DateFor(2026, 12, 20))
		assert.Equal(t, []string{"2026-10-12..2026-10-31", "2026-12-10..2026-12-19"}, gaps(meter))
	})
	t.Run("no gap without a date or with the fallback date of code 156", func(t *testing.T) {
		inactivate(meter, "2027-01-04")
		require.NoError(t, db.MeteringPointsSetStatus(ctx, tenant, model.ACTIVE, nil, []string{meter}, nil, nil))
		assert.NotContains(t, gaps(meter), "2027-01-05..2027-01-14")
		assert.Len(t, gaps(meter), 2)

		inactivate(meter, "2027-01-04")
		day := civil.DateFor(2027, 1, 15)
		require.NoError(t, db.ActivateMeteringPointsByGridOperator(ctx, tenant, nil, []string{meter}, &day, nil, true))
		assert.Len(t, gaps(meter), 2, "date is only a fallback")
		var status string
		require.NoError(t, testDB.DbInstance.Get(&status, `SELECT status FROM base.meteringpoint WHERE metering_point_id = $1 AND flag = 1`, meter))
		assert.Equal(t, "ACTIVE", status, "reactivated as before")

		inactivate(meter, "2027-01-04")
		require.NoError(t, db.ActivateMeteringPointsByGridOperator(ctx, tenant, nil, []string{meter}, &day, nil, false))
		assert.Contains(t, gaps(meter), "2027-01-05..2027-01-14", "a real date of the grid operator records it")
	})
	t.Run("no gap for a moved entry, an entry without an end or an entry never active", func(t *testing.T) {
		insert(moved, other, "INACTIVE", "2026-03-01", model.F_MOVED)
		insert(never, pid, "INACTIVE", "2999-12-31", model.F_ASSIGNED)
		for _, m := range []string{moved, never} {
			activate(m, civil.DateFor(2026, 11, 1))
			assert.Empty(t, gaps(m), m)
		}
	})
	t.Run("the sync of the grid operator's list records it too", func(t *testing.T) {
		insert(synced, pid, "INACTIVE", "2026-10-11", model.F_ASSIGNED)
		from := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC).UnixMilli() // noon: the same day in every zone
		require.NoError(t, db.UpdateActiveMeteringPoints(ctx, tenant,
			[]model.Meter{{MeteringPoint: synced, Direction: "CONSUMPTION", From: from}}))
		assert.Equal(t, []string{"2026-10-12..2026-10-31"}, gaps(synced))
	})
	t.Run("the sync with several slices ends the gap before the earliest slice after inactivesince", func(t *testing.T) {
		const sliced = "AT0030000000000000000000000310005"
		insert(sliced, pid, "INACTIVE", "2026-10-11", model.F_ASSIGNED)
		noon := func(m time.Month, d int) int64 { return time.Date(2026, m, d, 12, 0, 0, 0, time.UTC).UnixMilli() }
		require.NoError(t, db.UpdateActiveMeteringPoints(ctx, tenant, []model.Meter{
			{MeteringPoint: sliced, Direction: "CONSUMPTION", From: noon(12, 1)},
			{MeteringPoint: sliced, Direction: "CONSUMPTION", From: noon(11, 1)},
		}))
		assert.Equal(t, []string{"2026-10-12..2026-10-31"}, gaps(sliced))
	})
	t.Run("the sync without From records no gap but activates", func(t *testing.T) {
		const noFrom = "AT0030000000000000000000000310006"
		insert(noFrom, pid, "INACTIVE", "2026-10-11", model.F_ASSIGNED)
		require.NoError(t, db.UpdateActiveMeteringPoints(ctx, tenant, []model.Meter{{MeteringPoint: noFrom, Direction: "CONSUMPTION"}}))
		assert.Empty(t, gaps(noFrom))
		var status string
		require.NoError(t, testDB.DbInstance.Get(&status, `SELECT status FROM base.meteringpoint WHERE metering_point_id = $1 AND flag = 1`, noFrom))
		assert.Equal(t, "ACTIVE", status)
	})
	t.Run("the member's metering points carry the gaps, empty without", func(t *testing.T) {
		list, err := db.GetParticipants(ctx, tenant)
		require.NoError(t, err)
		one, err := db.GetParticipant(ctx, tenant, pid)
		require.NoError(t, err)
		for _, p := range append(list, one) {
			if p.Id.String() != pid {
				continue
			}
			byId := map[string]*model.MeteringPoint{}
			for _, m := range p.MeteringPoint {
				byId[m.MeteringPoint] = m
			}
			require.Contains(t, byId, meter)
			assert.Equal(t, []model.MeterGap{
				{From: civil.DateFor(2026, 10, 12), To: civil.DateFor(2026, 10, 31)},
				{From: civil.DateFor(2026, 12, 10), To: civil.DateFor(2026, 12, 19)},
				{From: civil.DateFor(2027, 1, 5), To: civil.DateFor(2027, 1, 14)},
			}, byId[meter].State.Gaps)
			assert.Empty(t, byId[never].State.Gaps)
		}
		found, err := db.FindAllMeteringByTenant(ctx, tenant, pid, []string{meter})
		require.NoError(t, err)
		require.Len(t, found, 1)
		assert.Len(t, found[0].State.Gaps, 3)
	})
}

// The gaps are read for the asked metering points (and the member of the filter) only, not for the whole tenant.
func TestSelectMeteringPoints_readsGapsOfTheAskedPointsOnly(t *testing.T) {
	dbx, mock := newTxMock(t)
	const meter = "AT0020001110000010011111001"
	mock.ExpectQuery(`SELECT (.+) FROM "base"."meteringpoint", (.+)`).WillReturnRows(sqlmock.NewRows([]string{"metering_point_id"}).AddRow(meter))
	mock.ExpectQuery(`FROM "base"."meteringpoint_gap" WHERE \(\("tenant" = \$1\) AND \("metering_point_id" IN \(\$2\)\) AND \("participant_id" = \$3\)\)`).
		WithArgs("TE000310", meter, "c3100000-0000-0000-0000-000000000001").
		WillReturnRows(sqlmock.NewRows([]string{"metering_point_id", "participant_id", "gap_from", "gap_to"}))
	pid := "c3100000-0000-0000-0000-000000000001"

	_, err := selectMeteringPoints(context.Background(), dbx, "TE000310", []string{meter}, meterFilter{participantId: &pid})

	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Pre-existing error: getParticipant only logged an error of completeParticipant, GET /participant/{id} answered 200
// without the metering points' gaps. The error is returned.
func TestGetParticipant_returnsTheErrorOfTheGapQuery(t *testing.T) {
	dbx, mock := newTxMock(t)
	mock.ExpectQuery(`FROM "base"."participant"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("c3100000-0000-0000-0000-000000000001"))
	mock.ExpectQuery(`FROM "base"."meteringpoint"`).WillReturnRows(sqlmock.NewRows([]string{"metering_point_id"}).AddRow("AT0020001110000010011111001"))
	mock.ExpectQuery(`FROM "base"."meteringpoint_gap"`).WillReturnError(errors.New("gap query failed"))

	_, err := getParticipant(context.Background(), dbx, "c3100000-0000-0000-0000-000000000001")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "gap query failed")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Migration 20261212120000: base.meteringpoint_gap up, down (the table is gone) and up again.
func TestMeteringPointGapMigrationUpDown(t *testing.T) {
	dbx, m := migrationDB(t, "meteringpoint_gap_migration_test")
	const gapMigration = 20261212120000
	exists := func() bool {
		var found bool
		require.NoError(t, dbx.Get(&found, `SELECT to_regclass('base.meteringpoint_gap') IS NOT NULL`))
		return found
	}
	require.NoError(t, m.Migrate(gapMigration))
	assert.True(t, exists(), "up")
	// the range check
	_, err := dbx.Exec(`INSERT INTO base.meteringpoint_gap (tenant, metering_point_id, participant_id, gap_from, gap_to)
		VALUES ('T', 'M', gen_random_uuid(), '2026-10-12', '2026-10-11')`)
	assert.Error(t, err, "gap_from after gap_to")
	require.NoError(t, m.Steps(-1))
	assert.False(t, exists(), "down")
	require.NoError(t, m.Migrate(gapMigration))
	assert.True(t, exists(), "up again")
}
