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

// platform#117: the confirmation in a community that is not online activates the metering points without a date. Each
// starts at the later of its "registered since" and the member's "member since", with the open end; the response
// carries the stored dates (web keeps it).
func TestConfirmParticipant_offlineSetsDates(t *testing.T) {
	const memberLater = "AT0030000000000000000000000119001"
	const registeredLater = "AT0030000000000000000000000119002"
	f := newAdFixture(t, "TE000119", false, "NEW", "2026-11-10")
	f.meter(memberLater, "INIT", "NEW", "2026-11-01", nil)
	f.meter(registeredLater, "INIT", "NEW", "2026-11-20", nil)
	db, err := database.GetDB(context.Background())
	require.NoError(t, err)

	w := call(NewParticipantHandler(db).confirmParticipant(), "POST", `[{"meteringPoint":"`+memberLater+`"}]`,
		map[string]string{"id": f.participant}, f.tenant)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var got model.EegParticipant
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Len(t, got.MeteringPoint, 2)
	want := map[string]civil.Date{memberLater: civil.DateFor(2026, 11, 10), registeredLater: civil.DateFor(2026, 11, 20)}
	for _, m := range got.MeteringPoint {
		_, active := f.dates(m.MeteringPoint)
		assert.Equal(t, want[m.MeteringPoint].String(), active, m.MeteringPoint)
		assert.Equal(t, model.S_ACTIVE, m.Status)
		assert.Equal(t, model.ACTIVE, m.ProcessState)
		require.NotNil(t, m.State)
		assert.Equal(t, want[m.MeteringPoint], m.State.ActiveSince.Date, m.MeteringPoint)
		assert.Equal(t, civil.DateFor(2999, 12, 31), m.State.InactiveSince.Date, m.MeteringPoint)
	}
}
