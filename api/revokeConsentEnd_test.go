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

// platform#327: a consent may end from the current day to the 30th working day after it. Today is 26.11.2026, the last
// day 13.01.2027 (see registrationDate_test.go).
func TestRevokeConsentEndWindow(t *testing.T) {
	const zp = "AT0030000000000000000000000953110"
	ownerChange(t, zp, "2025-01-01", "2025-06-15", "2025-06-16", 0)
	member := "c1050001-0000-0000-0000-" + zp[len(zp)-12:]
	fixToday(t, adToday)
	vienna, err := time.LoadLocation("Europe/Vienna")
	require.NoError(t, err)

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
			var sent []civil.Date
			orig := mqttclient.RevokeMeteringPoint
			t.Cleanup(func() { mqttclient.RevokeMeteringPoint = orig })
			mqttclient.RevokeMeteringPoint = func(_ *model.Eeg, _ *model.MeteringPoint, consentEnd int64, _ *string) error {
				sent = append(sent, civil.DateOf(time.UnixMilli(consentEnd).In(vienna)))
				return nil
			}
			body := fmt.Sprintf(`{"meteringPoints":[{"meter":%q,"direction":"CONSUMPTION"}],"from":%d}`, zp, tc.end.UnixMilli())
			req, _ := http.NewRequest("POST", "/meteringpoint/"+member+"/revokemeters", strings.NewReader(body))
			req = mux.SetURLVars(req, map[string]string{"pid": member})
			w := httptest.NewRecorder()
			newTestMeteringHandler(t).requestRevokeMeteringPoint()(w, req, &middleware.PlatformClaims{Username: "test"}, "TE001006")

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
