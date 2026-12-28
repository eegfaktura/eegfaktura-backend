package database

import (
	"context"
	"database/sql"
	"testing"

	"at.ourproject/vfeeg-backend/model"
	"github.com/jjeffery/civil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// day formats a date column, "" for NULL.
func day(d sql.NullTime) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format("2006-01-02")
}

// platform#117: a revocation (CCMI/CCMC) of an entry without an end date sets one; only an INIT entry stays without.
func TestMeteringPointRevokeByConsentId_emptyEndDate(t *testing.T) {
	ctx := context.Background()
	db, err := GetTestDB(ctx, testDB)
	require.NoError(t, err)

	const tenant = "TE000117"
	const (
		active         = "AT0030000000000000000000990117001"
		activeRejected = "AT0030000000000000000000990117002"
		inactive       = "AT0030000000000000000000990117003"
		initial        = "AT0030000000000000000000990117004"
		noStart        = "AT0030000000000000000000990117005"
		lateStart      = "AT0030000000000000000000990117006"
	)
	removeTestTenant(t, tenant)
	_, err = testDB.DbInstance.Exec(`INSERT INTO base.eeg (tenant, name, description, "rcNumber", area, gridoperator_code,
		gridoperator_name, "communityId", street, "streetNumber", city, zip, email)
		VALUES ($1, 'END-DATE', 'End-Date-Test', $2, 'LOCAL', 'AT003000', 'Netz OÖ',
		 'AT00300000000TC000117000000000001', 'Weg', '1', 'Linz', '4020', 'end-date@example.org')`, tenant, tenant)
	require.NoError(t, err)
	t.Cleanup(func() { removeTestTenant(t, tenant) })
	insertEndedRejectFixture(t, tenant, map[string][3]string{
		active:         {"ACTIVE", "ACTIVE", ""},
		activeRejected: {"ACTIVE", "INVALID", ""},
		inactive:       {"INACTIVE", "INACTIVE", ""},
		initial:        {"INIT", "PENDING", ""},
		noStart:        {"ACTIVE", "ACTIVE", "2999-12-31"},
		lateStart:      {"ACTIVE", "ACTIVE", "2999-12-31"},
	})
	_, err = testDB.DbInstance.Exec(`UPDATE base.meteringpoint SET activesince = NULL
		WHERE tenant = $1 AND metering_point_id NOT IN ($2, $3)`, tenant, active, activeRejected)
	require.NoError(t, err)
	_, err = testDB.DbInstance.Exec(`UPDATE base.meteringpoint SET "registeredSince" = '2026-11-15'
		WHERE tenant = $1 AND metering_point_id = $2`, tenant, lateStart)
	require.NoError(t, err)
	_, err = testDB.DbInstance.Exec(`UPDATE base.meteringpoint SET consent_id = 'C-' || right(metering_point_id, 3)
		WHERE tenant = $1`, tenant)
	require.NoError(t, err)

	end := civil.DateFor(2026, 10, 1)
	for meter, consent := range map[string]string{active: "C-001", activeRejected: "C-002", inactive: "C-003", initial: "C-004",
		noStart: "C-005", lateStart: "C-006"} {
		revoked, err := db.MeteringPointRevokeByConsentId(ctx, "", &consent, meter, end)
		require.NoError(t, err)
		require.Len(t, revoked, 1)
	}

	read := func(meter string) endedRejectRow { return readEndedRejectRow(t, testDB.DbInstance, tenant, meter) }
	r := read(active)
	assert.Equal(t, "2026-10-01", day(r.InactiveSince))
	assert.Equal(t, "2024-03-06", day(r.ActiveSince), "existing start stays")
	assert.Equal(t, "INACTIVE", r.Status)
	assert.Equal(t, "INACTIVE", r.ProcessState)

	// ends here with a rejection on it: INACTIVE, the rejection is kept (as with an end date before)
	r = read(activeRejected)
	assert.Equal(t, "2026-10-01", day(r.InactiveSince))
	assert.Equal(t, "INACTIVE", r.ProcessState)
	assert.Equal(t, "INVALID", r.LastProcessState.String)

	for _, m := range []string{inactive, noStart} {
		r = read(m)
		assert.Equal(t, "2026-10-01", day(r.InactiveSince), m)
		assert.Equal(t, "2024-03-06", day(r.ActiveSince), "empty start: registeredSince, "+m)
	}
	r = read(lateStart)
	assert.Equal(t, "2026-10-01", day(r.ActiveSince), "registeredSince after the end date: the start is the end date")

	r = read(initial)
	assert.Empty(t, day(r.InactiveSince), "INIT: stays without end date")
	assert.Empty(t, day(r.ActiveSince), "INIT: stays without start date")
	assert.Equal(t, "INIT", r.Status)
}

// platform#117: the two other writes of an end date (admin status INACTIVE, the grid operator's answer to a
// deregistration) fill an empty start date too.
func TestMeteringPointRevoke_fillsEmptyStartDate(t *testing.T) {
	ctx := context.Background()
	db, err := GetTestDB(ctx, testDB)
	require.NoError(t, err)

	const tenant = "TE000120"
	const (
		admin      = "AT0030000000000000000000990120001"
		adminLate  = "AT0030000000000000000000990120002"
		answer     = "AT0030000000000000000000990120003"
		answerLate = "AT0030000000000000000000990120004"
		kept       = "AT0030000000000000000000990120005"
	)
	removeTestTenant(t, tenant)
	t.Cleanup(func() { removeTestTenant(t, tenant) })
	rows := map[string][3]string{}
	for _, m := range []string{admin, adminLate, answer, answerLate, kept} {
		rows[m] = [3]string{"ACTIVE", "ACTIVE", "2999-12-31"}
	}
	insertEndedRejectFixture(t, tenant, rows)
	_, err = testDB.DbInstance.Exec(`UPDATE base.meteringpoint SET activesince = NULL
		WHERE tenant = $1 AND metering_point_id <> $2`, tenant, kept)
	require.NoError(t, err)
	_, err = testDB.DbInstance.Exec(`UPDATE base.meteringpoint SET "registeredSince" = '2026-11-15'
		WHERE tenant = $1 AND metering_point_id IN ($2, $3)`, tenant, adminLate, answerLate)
	require.NoError(t, err)

	end := civil.DateFor(2026, 10, 1)
	for _, m := range []string{admin, adminLate, kept} {
		require.NoError(t, db.MeteringPointRevoke(ctx, tenant, m, end))
	}
	for _, m := range []string{answer, answerLate} {
		changed, err := db.MeteringPointRevokeActive(ctx, tenant, m, end)
		require.NoError(t, err)
		require.True(t, changed)
	}

	for m, start := range map[string]string{admin: "2024-03-06", answer: "2024-03-06", kept: "2024-03-06",
		adminLate: "2026-10-01", answerLate: "2026-10-01"} {
		r := readEndedRejectRow(t, testDB.DbInstance, tenant, m)
		assert.Equal(t, start, day(r.ActiveSince), m)
		assert.Equal(t, "2026-10-01", day(r.InactiveSince), m)
	}
}

// platform#117: an activation without a date (offline confirmation, admin status update) fills an empty start date with
// registeredSince (never after the end date) and an empty end date with the open end; existing dates stay.
func TestMeteringPointsSetStatus_activationWithoutDate(t *testing.T) {
	ctx := context.Background()
	db, err := GetTestDB(ctx, testDB)
	require.NoError(t, err)

	const tenant = "TE000118"
	const (
		empty      = "AT0030000000000000000000990118001"
		ended      = "AT0030000000000000000000990118002"
		adminEmpty = "AT0030000000000000000000990118003"
		adminEnded = "AT0030000000000000000000990118004"
		pending    = "AT0030000000000000000000990118005"
		lateStart  = "AT0030000000000000000000990118006"
	)
	removeTestTenant(t, tenant)
	t.Cleanup(func() { removeTestTenant(t, tenant) })
	insertEndedRejectFixture(t, tenant, map[string][3]string{
		empty:      {"INIT", "NEW", ""},
		ended:      {"INACTIVE", "INACTIVE", "2026-10-11"},
		adminEmpty: {"INIT", "NEW", ""},
		adminEnded: {"INACTIVE", "INACTIVE", "2026-10-11"},
		pending:    {"INIT", "NEW", ""},
		lateStart:  {"INACTIVE", "INACTIVE", "2026-10-11"},
	})
	_, err = testDB.DbInstance.Exec(`UPDATE base.meteringpoint SET activesince = NULL
		WHERE tenant = $1 AND (status = 'INIT' OR metering_point_id = $2)`, tenant, lateStart)
	require.NoError(t, err)
	_, err = testDB.DbInstance.Exec(`UPDATE base.meteringpoint SET "registeredSince" = '2026-11-15'
		WHERE tenant = $1 AND metering_point_id = $2`, tenant, lateStart)
	require.NoError(t, err)

	require.NoError(t, db.MeteringPointsSetStatus(ctx, tenant, model.ACTIVE, nil, []string{empty, ended, lateStart}, nil, nil))
	for _, m := range []string{adminEmpty, adminEnded} {
		require.NoError(t, db.UpdateProcessStatus(ctx, tenant, []string{m}, model.ACTIVE, nil, nil, nil, nil))
	}
	require.NoError(t, db.MeteringPointsSetStatus(ctx, tenant, model.PENDING, nil, []string{pending}, nil, nil))

	read := func(meter string) endedRejectRow { return readEndedRejectRow(t, testDB.DbInstance, tenant, meter) }
	for _, m := range []string{empty, adminEmpty} {
		r := read(m)
		assert.Equal(t, "2999-12-31", day(r.InactiveSince), m)
		assert.Equal(t, "2024-03-06", day(r.ActiveSince), m)
		assert.Equal(t, "ACTIVE", r.Status, m)
	}
	for _, m := range []string{ended, adminEnded} {
		r := read(m)
		assert.Equal(t, "2026-10-11", day(r.InactiveSince), m)
		assert.Equal(t, "2024-03-06", day(r.ActiveSince), m)
	}
	assert.Equal(t, "2026-10-11", day(read(lateStart).ActiveSince), "start never after the end date")
	r := read(pending)
	assert.Empty(t, day(r.InactiveSince), "only an activation sets the dates")
	assert.Empty(t, day(r.ActiveSince))
}
