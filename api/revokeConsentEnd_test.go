package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"at.ourproject/vfeeg-backend/api/middleware"
	"at.ourproject/vfeeg-backend/model"
	mqttclient "at.ourproject/vfeeg-backend/mqtt"
	"github.com/gorilla/mux"
	"github.com/jjeffery/civil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func viennaZone(t *testing.T) *time.Location {
	t.Helper()
	vienna, err := time.LoadLocation("Europe/Vienna")
	require.NoError(t, err)
	return vienna
}

// revokeWithEnd posts a revoke and records the consent end of each message to eda-xp.
func revokeWithEnd(t *testing.T, member, meter string, end time.Time) (*httptest.ResponseRecorder, []civil.Date) {
	t.Helper()
	var sent []civil.Date
	orig := mqttclient.RevokeMeteringPoint
	t.Cleanup(func() { mqttclient.RevokeMeteringPoint = orig })
	mqttclient.RevokeMeteringPoint = func(_ *model.Eeg, _ *model.MeteringPoint, consentEnd int64, _ *string) error {
		sent = append(sent, civil.DateOf(time.UnixMilli(consentEnd).In(end.Location())))
		return nil
	}
	body := fmt.Sprintf(`{"meteringPoints":[{"meter":%q,"direction":"CONSUMPTION"}],"from":%d}`, meter, end.UnixMilli())
	req, _ := http.NewRequest("POST", "/meteringpoint/"+member+"/revokemeters", strings.NewReader(body))
	req = mux.SetURLVars(req, map[string]string{"pid": member})
	w := httptest.NewRecorder()
	newTestMeteringHandler(t).requestRevokeMeteringPoint()(w, req, &middleware.PlatformClaims{Username: "test"}, "TE001006")
	return w, sent
}

// platform#327: a consent may end from the current day to the 30th working day after it. Today is 26.11.2026, the last
// day 13.01.2027 (see registrationDate_test.go).
func TestRevokeConsentEndWindow(t *testing.T) {
	const zp = "AT0030000000000000000000000953110"
	ownerChange(t, zp, "2025-01-01", "2025-06-15", "2025-06-16", 0)
	member := "c1050001-0000-0000-0000-" + zp[len(zp)-12:]
	fixToday(t, adToday)
	vienna := viennaZone(t)

	for _, tc := range []struct {
		name string
		end  time.Time
		ok   bool
	}{
		{"yesterday", time.Date(2026, 11, 25, 23, 59, 0, 0, vienna), false},
		{"today, midnight", time.Date(2026, 11, 26, 0, 0, 0, 0, vienna), true},
		{"today, evening", time.Date(2026, 11, 26, 23, 59, 0, 0, vienna), true},
		{"last day", time.Date(2027, 1, 13, 0, 0, 0, 0, vienna), true},
		{"day after the last", time.Date(2027, 1, 14, 0, 0, 0, 0, vienna), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, sent := revokeWithEnd(t, member, zp, tc.end)

			if tc.ok {
				assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
				assert.Equal(t, []civil.Date{civil.DateOf(tc.end)}, sent)
				return
			}
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Contains(t, w.Body.String(), `"code":5014`)
			assert.Contains(t, w.Body.String(), "13.01.2027")
			assert.Empty(t, sent)
		})
	}
}

// A participation that starts tomorrow cannot end today: the confirmation would leave the metering point active.
func TestRevokeConsentEndBeforeStart(t *testing.T) {
	const zp = "AT0030000000000000000000000953111"
	ownerChange(t, zp, "2025-01-01", "2026-10-31", "2026-11-27", 0)
	member := "c1050001-0000-0000-0000-" + zp[len(zp)-12:]
	fixToday(t, adToday)
	vienna := viennaZone(t)

	w, sent := revokeWithEnd(t, member, zp, time.Date(2026, 11, 26, 12, 0, 0, 0, vienna))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), `"code":5014`)
	assert.Contains(t, w.Body.String(), "erst ab 27.11.2026 aktiv")
	assert.Empty(t, sent)

	w, sent = revokeWithEnd(t, member, zp, time.Date(2026, 11, 27, 12, 0, 0, 0, vienna))
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, []civil.Date{civil.DateFor(2026, 11, 27)}, sent)
}
