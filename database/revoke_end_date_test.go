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

// insertEndDateTenant creates a community and one member ("member since" 2024-01-01) with the given metering points
// (status, process state, end date; started and registered 2024-03-06); noStart are left without a start date.
func insertEndDateTenant(t *testing.T, tenant string, rows map[string][3]string, noStart ...string) {
	t.Helper()
	removeTestTenant(t, tenant)
	_, err := testDB.DbInstance.Exec(`INSERT INTO base.eeg (tenant, name, description, "rcNumber", area, gridoperator_code,
		gridoperator_name, "communityId", street, "streetNumber", city, zip, email)
		VALUES ($1, 'END-DATE', 'End-Date-Test', $2, 'LOCAL', 'AT003000', 'Netz OÖ',
		 'AT00300000000TC000117000000000001', 'Weg', '1', 'Linz', '4020', 'end-date@example.org')`, tenant, tenant)
	require.NoError(t, err)
	t.Cleanup(func() { removeTestTenant(t, tenant) })
	insertEndedRejectFixture(t, tenant, rows)
	execEndDate(t, `UPDATE base.participant SET "participantSince" = '2024-01-01' WHERE tenant = $1`, tenant)
	execEndDate(t, `UPDATE base.meteringpoint SET consent_id = 'C-' || right(metering_point_id, 6) WHERE tenant = $1`, tenant)
	for _, m := range noStart {
		execEndDate(t, `UPDATE base.meteringpoint SET activesince = NULL WHERE tenant = $1 AND metering_point_id = $2`, tenant, m)
	}
}

func execEndDate(t *testing.T, q string, args ...interface{}) {
	t.Helper()
	_, err := testDB.DbInstance.Exec(q, args...)
	require.NoError(t, err)
}

// ccmi revokes a metering point of insertEndDateTenant with its consent id (AUFHEBUNG_CCMI/CCMC).
func ccmi(t *testing.T, db Database, meter string, end civil.Date) {
	t.Helper()
	consent := "C-" + meter[len(meter)-6:]
	revoked, err := db.MeteringPointRevokeByConsentId(context.Background(), "", &consent, meter, end)
	require.NoError(t, err)
	require.Len(t, revoked, 1)
}

// assertEntry compares the dates ("" = none) and the status of the assigned entry.
func assertEntry(t *testing.T, tenant, meter, activeSince, inactiveSince, status string) {
	t.Helper()
	r := readEndedRejectRow(t, testDB.DbInstance, tenant, meter)
	assert.Equal(t, activeSince, day(r.ActiveSince), "activesince of "+meter)
	assert.Equal(t, inactiveSince, day(r.InactiveSince), "inactivesince of "+meter)
	assert.Equal(t, status, r.Status, "status of "+meter)
}

// platform#117: a revocation (CCMI/CCMC) of an ACTIVE entry leaves neither date empty; an INIT or INACTIVE entry with
// no dates gets none.
func TestMeteringPointRevokeByConsentId_emptyDates(t *testing.T) {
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
		memberLater    = "AT0030000000000000000000990117007"
		ended          = "AT0030000000000000000000990117008"
		archived       = "AT0030000000000000000000990117009"
	)
	insertEndDateTenant(t, tenant, map[string][3]string{
		active:         {"ACTIVE", "ACTIVE", ""},
		activeRejected: {"ACTIVE", "INVALID", ""},
		inactive:       {"INACTIVE", "INACTIVE", ""},
		initial:        {"INIT", "PENDING", ""},
		noStart:        {"ACTIVE", "ACTIVE", ""},
		lateStart:      {"ACTIVE", "ACTIVE", "2999-12-31"},
		memberLater:    {"ACTIVE", "ACTIVE", "2999-12-31"},
		ended:          {"INACTIVE", "INACTIVE", ""},
		archived:       {"INACTIVE", "ARCHIVED", ""},
	}, activeRejected, inactive, initial, noStart, lateStart, memberLater, archived)
	execEndDate(t, `UPDATE base.meteringpoint SET "registeredSince" = '2026-11-15' WHERE tenant = $1 AND metering_point_id = $2`,
		tenant, lateStart)
	execEndDate(t, `UPDATE base.meteringpoint SET flag = 2 WHERE tenant = $1 AND metering_point_id = $2`, tenant, archived)

	end := civil.DateFor(2026, 10, 1)
	for _, m := range []string{active, activeRejected, inactive, initial, noStart, lateStart, ended, archived} {
		ccmi(t, db, m, end)
	}
	execEndDate(t, `UPDATE base.participant SET "participantSince" = '2025-05-01' WHERE tenant = $1`, tenant)
	ccmi(t, db, memberLater, end)

	assertEntry(t, tenant, active, "2024-03-06", "2026-10-01", "INACTIVE") // existing start stays
	assertEntry(t, tenant, noStart, "2024-03-06", "2026-10-01", "INACTIVE")
	assertEntry(t, tenant, memberLater, "2025-05-01", "2026-10-01", "INACTIVE") // "member since" is later
	assertEntry(t, tenant, lateStart, "2026-10-01", "2026-10-01", "INACTIVE")   // never after the end date
	assertEntry(t, tenant, ended, "2024-03-06", "2026-10-01", "INACTIVE")
	assertEntry(t, tenant, inactive, "", "", "INACTIVE")
	assertEntry(t, tenant, initial, "", "", "INIT")
	var dates int
	require.NoError(t, testDB.DbInstance.Get(&dates, `SELECT count(activesince) + count(inactivesince) FROM base.meteringpoint
		WHERE tenant = $1 AND metering_point_id = $2`, tenant, archived))
	assert.Zero(t, dates, "archived, never active")

	// ends here with a rejection on it: INACTIVE, the rejection is kept (as with a start date)
	assertEntry(t, tenant, activeRejected, "2024-03-06", "2026-10-01", "INACTIVE")
	r := readEndedRejectRow(t, testDB.DbInstance, tenant, activeRejected)
	assert.Equal(t, "INACTIVE", r.ProcessState)
	assert.Equal(t, "INVALID", r.LastProcessState.String)
}

// platform#117: the two other writes of an end date (admin status INACTIVE, the grid operator's answer to a
// deregistration) fill the empty start date of an ACTIVE entry; an INIT entry never gets one, also not later.
func TestMeteringPointRevoke_startDate(t *testing.T) {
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
		initTwice  = "AT0030000000000000000000990120006"
		initCcmi   = "AT0030000000000000000000990120007"
	)
	insertEndDateTenant(t, tenant, map[string][3]string{
		admin:      {"ACTIVE", "ACTIVE", ""},
		adminLate:  {"ACTIVE", "ACTIVE", "2999-12-31"},
		answer:     {"ACTIVE", "ACTIVE", ""},
		answerLate: {"ACTIVE", "ACTIVE", "2999-12-31"},
		kept:       {"ACTIVE", "ACTIVE", "2999-12-31"},
		initTwice:  {"INIT", "NEW", ""},
		initCcmi:   {"INIT", "NEW", ""},
	}, admin, adminLate, answer, answerLate, initTwice, initCcmi)
	execEndDate(t, `UPDATE base.meteringpoint SET "registeredSince" = '2026-11-15'
		WHERE tenant = $1 AND metering_point_id IN ($2, $3)`, tenant, adminLate, answerLate)

	end := civil.DateFor(2026, 10, 1)
	for _, m := range []string{admin, adminLate, kept, initTwice, initTwice, initCcmi} {
		require.NoError(t, db.UpdateProcessStatus(ctx, tenant, []string{m}, model.INACTIVE, nil, nil, &end, nil))
	}
	ccmi(t, db, initCcmi, end)
	for _, m := range []string{answer, answerLate} {
		changed, err := db.MeteringPointRevokeActive(ctx, tenant, m, end)
		require.NoError(t, err)
		require.True(t, changed)
	}

	for m, start := range map[string]string{admin: "2024-03-06", answer: "2024-03-06", kept: "2024-03-06",
		adminLate: "2026-10-01", answerLate: "2026-10-01", initTwice: "", initCcmi: ""} {
		assertEntry(t, tenant, m, start, "2026-10-01", "INACTIVE")
	}
}
