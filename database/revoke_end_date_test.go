package database

import (
	"context"
	"testing"

	"at.ourproject/vfeeg-backend/model"
	"github.com/jjeffery/civil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// endDateRow reads the dates and states of the assigned entry of a metering point; "" is NULL.
func endDateRow(t *testing.T, tenant, meter string) (r struct {
	Status        string `db:"status"`
	ProcessState  string `db:"process_state"`
	LastState     string `db:"last_process_state"`
	ActiveSince   string `db:"activesince"`
	InactiveSince string `db:"inactivesince"`
}) {
	t.Helper()
	require.NoError(t, testDB.DbInstance.Get(&r, `SELECT status, process_state,
		COALESCE(last_process_state, '') AS last_process_state,
		COALESCE(to_char(activesince, 'YYYY-MM-DD'), '') AS activesince,
		COALESCE(to_char(inactivesince, 'YYYY-MM-DD'), '') AS inactivesince
		FROM base.meteringpoint WHERE tenant = $1 AND metering_point_id = $2 AND flag = 1`, tenant, meter))
	return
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
	})
	_, err = testDB.DbInstance.Exec(`UPDATE base.meteringpoint SET consent_id = 'C-' || right(metering_point_id, 3)
		WHERE tenant = $1`, tenant)
	require.NoError(t, err)

	end := civil.DateFor(2026, 10, 1)
	for meter, consent := range map[string]string{active: "C-001", activeRejected: "C-002", inactive: "C-003", initial: "C-004"} {
		revoked, err := db.MeteringPointRevokeByConsentId(ctx, "", &consent, meter, end)
		require.NoError(t, err)
		require.Len(t, revoked, 1)
	}

	r := endDateRow(t, tenant, active)
	assert.Equal(t, "2026-10-01", r.InactiveSince)
	assert.Equal(t, "INACTIVE", r.Status)
	assert.Equal(t, "INACTIVE", r.ProcessState)

	// ends here with a rejection on it: INACTIVE, the rejection is kept (as with an end date before)
	r = endDateRow(t, tenant, activeRejected)
	assert.Equal(t, "2026-10-01", r.InactiveSince)
	assert.Equal(t, "INACTIVE", r.ProcessState)
	assert.Equal(t, "INVALID", r.LastState)

	assert.Equal(t, "2026-10-01", endDateRow(t, tenant, inactive).InactiveSince)

	r = endDateRow(t, tenant, initial)
	assert.Empty(t, r.InactiveSince, "INIT: stays without end date")
	assert.Equal(t, "INIT", r.Status)
}

// platform#117: an activation without a date (offline confirmation, admin status update) sets the open end when the
// end date is empty; existing dates stay and no start date is made up.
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
	)
	removeTestTenant(t, tenant)
	t.Cleanup(func() { removeTestTenant(t, tenant) })
	insertEndedRejectFixture(t, tenant, map[string][3]string{
		empty:      {"INIT", "NEW", ""},
		ended:      {"INACTIVE", "INACTIVE", "2026-10-11"},
		adminEmpty: {"INIT", "NEW", ""},
		adminEnded: {"INACTIVE", "INACTIVE", "2026-10-11"},
		pending:    {"INIT", "NEW", ""},
	})
	_, err = testDB.DbInstance.Exec(`UPDATE base.meteringpoint SET activesince = NULL
		WHERE tenant = $1 AND status = 'INIT'`, tenant)
	require.NoError(t, err)

	require.NoError(t, db.MeteringPointsSetStatus(ctx, tenant, model.ACTIVE, nil, []string{empty, ended}, nil, nil))
	for _, m := range []string{adminEmpty, adminEnded} {
		require.NoError(t, db.UpdateProcessStatus(ctx, tenant, []string{m}, model.ACTIVE, nil, nil, nil, nil))
	}
	require.NoError(t, db.MeteringPointsSetStatus(ctx, tenant, model.PENDING, nil, []string{pending}, nil, nil))

	for _, m := range []string{empty, adminEmpty} {
		r := endDateRow(t, tenant, m)
		assert.Equal(t, "2999-12-31", r.InactiveSince, m)
		assert.Empty(t, r.ActiveSince, m)
		assert.Equal(t, "ACTIVE", r.Status, m)
	}
	for _, m := range []string{ended, adminEnded} {
		r := endDateRow(t, tenant, m)
		assert.Equal(t, "2026-10-11", r.InactiveSince, m)
		assert.Equal(t, "2024-03-06", r.ActiveSince, m)
		assert.Equal(t, "ACTIVE", r.Status, m)
	}
	assert.Empty(t, endDateRow(t, tenant, pending).InactiveSince, "only an activation sets the open end")
}
