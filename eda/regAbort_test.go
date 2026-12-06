package eda

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"at.ourproject/vfeeg-backend/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An abort (ABBRUCH_ECON/ABBRUCH_ECOF) is a notification as eda-xp sends it: community id and responseData with the
// metering point and the code, no meter and no meterList (261205-mm4, eda-xp#80).
func TestRegistrationAbort_rejectsTheNamedMeteringPoints(t *testing.T) {
	const tenant = "TE000261"
	const ecId = "AT00300000000TC000261000000000001"
	const named, other = "AT0030000000000000000000000261001", "AT0030000000000000000000000261002"
	cleanupCommunities(t, tenant)
	_, err := testDB.DbInstance.Exec(`INSERT INTO base.eeg
		(tenant, name, description, "rcNumber", area, gridoperator_code, gridoperator_name, "communityId",
		 street, "streetNumber", city, zip, email)
		VALUES ($1, 'EEG-261', 'Test 261', 'TE000261', 'LOCAL', 'AT003000', 'Netz OÖ', $2,
		 'Weg', '1', 'Linz', '4020', 'test-261@example.org')`, tenant, ecId)
	require.NoError(t, err)

	tests := []struct {
		name     string
		code     model.EbMsMessageType
		protocol model.EdaProtocol
	}{
		{"ABBRUCH_ECON", model.EBMS_ONLINE_REG_ABORT, model.EC_REQ_ONL},
		{"ABBRUCH_ECOF", model.EBMS_OFFLINE_REG_ABORT, model.EC_REQ_OFF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var handle func(model.SubscribeMessage)
			for _, s := range getSubsriptions(context.Background()) {
				if s.Protocol == tt.protocol {
					handle = s.Handler
				}
			}
			require.NotNil(t, handle)
			for _, m := range []string{named, other} {
				_, err := testDB.DbInstance.Exec(`INSERT INTO base.meteringpoint (metering_point_id, participant_id, tenant, direction,
					status, process_state, "modifiedAt", "modifiedBy", "registeredSince", flag)
					VALUES ($1, 'ea1142dc-03da-15ee-b82b-5a985b4b033a', $2, 'CONSUMPTION', 'INIT', 'PENDING', now(), 'test',
					 '2026-10-01', 1)`, m, tenant)
				require.NoError(t, err)
			}
			t.Cleanup(func() {
				_, _ = testDB.DbInstance.Exec(`DELETE FROM base.meteringpoint WHERE tenant = $1`, tenant)
				_, _ = testDB.DbInstance.Exec(`DELETE FROM base.notification WHERE tenant = $1`, tenant)
			})

			msg := model.SubscribeMessage{MessageCode: tt.code, Protocol: tt.protocol, Tenant: tenant}
			require.NoError(t, json.Unmarshal([]byte(fmt.Sprintf(`{"conversationId":"RC000261202612050000000000000261","messageId":"AT003000202612050000000000000261","sender":"AT003000","receiver":"TE000261","messageCode":"%s","requestId":"F261","ecId":"%s","responseData":[{"meteringPoint":"%s","responseCode":[99]}]}`,
				tt.code, ecId, named)), &msg.Payload))
			require.Empty(t, msg.Payload.Meters(), "the abort carries no meter and no meterList")

			handle(msg)

			state := func(meter string) (s struct {
				State string `db:"process_state"`
				Code  *int16 `db:"statusCode"`
			}) {
				require.NoError(t, testDB.DbInstance.Get(&s, `SELECT process_state, "statusCode" FROM base.meteringpoint
					WHERE tenant = $1 AND metering_point_id = $2`, tenant, meter))
				return
			}
			got := state(named)
			assert.Equal(t, string(model.REJECTED), got.State)
			require.NotNil(t, got.Code)
			assert.Equal(t, int16(99), *got.Code)
			assert.Equal(t, string(model.PENDING), state(other).State, "a metering point the abort does not name stays as it is")

			var n int
			require.NoError(t, testDB.DbInstance.Get(&n, `SELECT count(*) FROM base.notification WHERE tenant = $1
				AND notification->>'type' = $2 AND (notification->'meteringPoints')::jsonb ? $3`, tenant, string(tt.code), named))
			assert.Equal(t, 1, n)
			assert.Equal(t, 1, historyRows(t, tenant, msg.Payload.ConversationId))
		})
	}
}
