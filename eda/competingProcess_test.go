package eda

import (
	"encoding/json"
	"testing"

	"at.ourproject/vfeeg-backend/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// platform#324: code 86 (competing processes) restores the metering point, and the community is still told why. The
// notification shows the code of the grid operator; "0" stays reserved for 156 (web reads it as "already assigned").

// notificationsOf returns the responseCodes of every notification of a message type, keyed by its metering points.
func notificationsOf(t *testing.T, tenant string, code model.EbMsMessageType) map[string][]string {
	t.Helper()
	var rows []string
	require.NoError(t, testDB.DbInstance.Select(&rows, `SELECT notification::text FROM base.notification
		WHERE tenant = $1 AND notification->>'type' = $2`, tenant, string(code)))
	got := map[string][]string{}
	for _, r := range rows {
		var n struct {
			MeteringPoints []string `json:"meteringPoints"`
			ResponseCodes  []string `json:"responseCodes"`
		}
		require.NoError(t, json.Unmarshal([]byte(r), &n))
		key, err := json.Marshal(n.MeteringPoints)
		require.NoError(t, err)
		require.NotContains(t, got, string(key), "one notification per group")
		got[string(key)] = n.ResponseCodes
	}
	return got
}

func TestRegistrationRejection_competingProcessIsNotified(t *testing.T) {
	const tenant = "TE000324"
	const ecId = "AT00300000000TC000324000000000001"
	const meter = "AT0030000000000000000000000324001"

	tests := []struct {
		name     string
		code     model.EbMsMessageType
		protocol model.EdaProtocol
	}{
		{"ABLEHNUNG_ECON", model.EBMS_ONLINE_REG_REJECTION, model.EC_REQ_ONL},
		{"ABLEHNUNG_ECOF", model.EBMS_OFFLINE_REG_REJECTION, model.EC_REQ_OFF},
		{"ABBRUCH_ECON", model.EBMS_ONLINE_REG_ABORT, model.EC_REQ_ONL},
		{"ABBRUCH_ECOF", model.EBMS_OFFLINE_REG_ABORT, model.EC_REQ_OFF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			insertCommunity(t, tenant, ecId, meteringPointRow{meter, "INIT", "PENDING"})

			handleEcReqOnl(t, tenant, ecId, tt.code, tt.protocol, meter+":86")

			assert.Equal(t, map[string][]string{`["` + meter + `"]`: {ECON_RESPONSE_CODES[86]}},
				notificationsOf(t, tenant, tt.code))
			got := meteringPointOf(t, tenant, meter)
			assert.Equal(t, "PENDING", got.State, "restored as before")
			assert.Equal(t, "INIT", got.Status)
			assert.Nil(t, got.Code, "no code stored on the metering point")
		})
	}
}

func TestRegistrationRejection_code156KeepsZeroNotification(t *testing.T) {
	const tenant = "TE000325"
	const ecId = "AT00300000000TC000325000000000001"
	const meter = "AT0030000000000000000000000325001"
	insertCommunity(t, tenant, ecId, meteringPointRow{meter, "INIT", "PENDING"})

	msg := handleEcReqOnl(t, tenant, ecId, model.EBMS_ONLINE_REG_REJECTION, model.EC_REQ_ONL, meter+":156")

	assert.Equal(t, map[string][]string{`["` + meter + `"]`: {"0"}}, notificationsOf(t, tenant, msg.MessageCode))
}

func TestRegistrationRejection_competingProcessBesideOtherCodes(t *testing.T) {
	const tenant = "TE000326"
	const ecId = "AT00300000000TC000326000000000001"
	const a, b, c = "AT0030000000000000000000000326001", "AT0030000000000000000000000326002", "AT0030000000000000000000000326003"
	insertCommunity(t, tenant, ecId, meteringPointRow{a, "INIT", "PENDING"}, meteringPointRow{b, "INIT", "PENDING"},
		meteringPointRow{c, "INIT", "PENDING"})

	msg := handleEcReqOnl(t, tenant, ecId, model.EBMS_ONLINE_REG_REJECTION, model.EC_REQ_ONL, a+":86", b+":188", c+":86")

	assert.Equal(t, map[string][]string{
		`["` + a + `","` + c + `"]`: {ECON_RESPONSE_CODES[86]},
		`["` + b + `"]`:             {ECON_RESPONSE_CODES[188]},
	}, notificationsOf(t, tenant, msg.MessageCode))
	assert.Equal(t, "PENDING", meteringPointOf(t, tenant, a).State)
	assert.Equal(t, "INVALID", meteringPointOf(t, tenant, b).State)
	assert.Equal(t, "PENDING", meteringPointOf(t, tenant, c).State)
}
