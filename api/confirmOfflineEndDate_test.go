package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"at.ourproject/vfeeg-backend/api/middleware"
	"at.ourproject/vfeeg-backend/database"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// platform#117: the confirmation in a community that is not online activates the metering points without a date; they
// get the open end date, no start date.
func TestConfirmParticipant_offlineSetsOpenEnd(t *testing.T) {
	const (
		tenant      = "TE000119"
		participant = "ca100000-0000-4000-8000-000000000119"
		meter       = "AT0030000000000000000000000119001"
	)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		_, err := testDB.DbInstance.Exec(q, args...)
		require.NoError(t, err)
	}
	cleanup := func() {
		exec(`DELETE FROM base.participant WHERE tenant = $1`, tenant)
		exec(`DELETE FROM base.eeg WHERE tenant = $1`, tenant)
	}
	cleanup()
	t.Cleanup(cleanup)
	exec(`INSERT INTO base.eeg (tenant, name, description, "rcNumber", area, gridoperator_code, gridoperator_name,
		"communityId", street, "streetNumber", city, zip, email, online)
		VALUES ($1, 'Offline', 'Offline', $2, 'LOCAL', 'AT003000', 'Netz', 'AT00300000000TC000119000000000001',
		'Weg', '1', 'Linz', '4020', 'office@example.org', false)`, tenant, tenant)
	exec(`INSERT INTO base.participant (id, tenant, firstname, lastname, status, "createdBy", "lastModifiedBy")
		VALUES ($1, $2, 'Offline', 'Muster', 'NEW', 'test', 'test')`, participant, tenant)
	for _, typ := range []string{"BILLING", "RESIDENCE"} {
		exec(`INSERT INTO base.address (participant_id, type, street, "streetNumber", city, zip)
			VALUES ($1, $2, 'Weg', '1', 'Linz', '4020')`, participant, typ)
	}
	exec(`INSERT INTO base.meteringpoint (metering_point_id, participant_id, tenant, direction, status, process_state,
		"modifiedAt", "modifiedBy", "registeredSince")
		VALUES ($1, $2, $3, 'CONSUMPTION', 'INIT', 'NEW', now(), 'test', '2026-11-01')`, meter, participant, tenant)
	exec(`INSERT INTO base.metering_partition_factor (metering_point_id, participant_id, tenant, "partFact", "createdBy")
		VALUES ($1, $2, $3, 100, 'test')`, meter, participant, tenant)

	db, err := database.GetDB(context.Background())
	require.NoError(t, err)
	req, _ := http.NewRequest("POST", "/participant/"+participant+"/confirm",
		strings.NewReader(`[{"meteringPoint":"`+meter+`"}]`))
	req = mux.SetURLVars(req, map[string]string{"id": participant})
	w := httptest.NewRecorder()

	NewParticipantHandler(db).confirmParticipant()(w, req, &middleware.PlatformClaims{Username: "test"}, tenant)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var got struct {
		Status        string  `db:"status"`
		ActiveSince   *string `db:"activesince"`
		InactiveSince *string `db:"inactivesince"`
	}
	require.NoError(t, testDB.DbInstance.Get(&got, `SELECT status, to_char(activesince, 'YYYY-MM-DD') AS activesince,
		to_char(inactivesince, 'YYYY-MM-DD') AS inactivesince
		FROM base.meteringpoint WHERE tenant = $1 AND metering_point_id = $2`, tenant, meter))
	assert.Equal(t, "ACTIVE", got.Status)
	assert.Nil(t, got.ActiveSince)
	require.NotNil(t, got.InactiveSince)
	assert.Equal(t, "2999-12-31", *got.InactiveSince)
}
