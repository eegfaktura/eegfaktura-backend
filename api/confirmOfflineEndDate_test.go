package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"at.ourproject/vfeeg-backend/database"
	"at.ourproject/vfeeg-backend/model"
	"github.com/jjeffery/civil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// platform#117: the confirmation in a community that is not online activates the metering points without a date; they
// start at "registered since" with the open end, and the response carries the stored dates (web keeps it).
func TestConfirmParticipant_offlineSetsDates(t *testing.T) {
	const meter = "AT0030000000000000000000000119001"
	f := newAdFixture(t, "TE000119", false, "NEW", "2026-01-01")
	f.meter(meter, "INIT", "NEW", "2026-11-01", nil)
	db, err := database.GetDB(context.Background())
	require.NoError(t, err)

	w := call(NewParticipantHandler(db).confirmParticipant(), "POST", `[{"meteringPoint":"`+meter+`"}]`,
		map[string]string{"id": f.participant}, f.tenant)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	_, active := f.dates(meter)
	assert.Equal(t, "2026-11-01", active)
	var got model.EegParticipant
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Len(t, got.MeteringPoint, 1)
	m := got.MeteringPoint[0]
	assert.Equal(t, model.S_ACTIVE, m.Status)
	assert.Equal(t, model.ACTIVE, m.ProcessState)
	require.NotNil(t, m.State)
	assert.Equal(t, civil.DateFor(2026, 11, 1), m.State.ActiveSince.Date)
	assert.Equal(t, civil.DateFor(2999, 12, 31), m.State.InactiveSince.Date)
}
