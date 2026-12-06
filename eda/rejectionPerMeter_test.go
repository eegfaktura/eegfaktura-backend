package eda

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"at.ourproject/vfeeg-backend/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// meteringPointRow is a metering point to insert for a handler test.
type meteringPointRow struct{ id, status, processState string }

// insertCommunity inserts a community and the metering points, removed again with the test.
func insertCommunity(t *testing.T, tenant, ecId string, points ...meteringPointRow) {
	t.Helper()
	cleanupCommunities(t, tenant)
	_, err := testDB.DbInstance.Exec(`INSERT INTO base.eeg
		(tenant, name, description, "rcNumber", area, gridoperator_code, gridoperator_name, "communityId",
		 street, "streetNumber", city, zip, email)
		VALUES ($1, 'EEG-test', 'Test', $3, 'LOCAL', 'AT003000', 'Netz OÖ', $2,
		 'Weg', '1', 'Linz', '4020', 'test@example.org')`, tenant, ecId, tenant)
	require.NoError(t, err)
	for _, p := range points {
		_, err := testDB.DbInstance.Exec(`INSERT INTO base.meteringpoint (metering_point_id, participant_id, tenant, direction,
			status, process_state, "modifiedAt", "modifiedBy", "registeredSince", flag)
			VALUES ($1, 'ea1142dc-03da-15ee-b82b-5a985b4b033a', $2, 'CONSUMPTION', $3, $4, now(), 'test', '2026-10-01', 1)`,
			p.id, tenant, p.status, p.processState)
		require.NoError(t, err)
	}
}

// meteringPointOf reads status, process state and stored code of a metering point.
func meteringPointOf(t *testing.T, tenant, meter string) (s struct {
	Status string `db:"status"`
	State  string `db:"process_state"`
	Code   *int16 `db:"statusCode"`
}) {
	t.Helper()
	require.NoError(t, testDB.DbInstance.Get(&s, `SELECT status, process_state, "statusCode" FROM base.meteringpoint
		WHERE tenant = $1 AND metering_point_id = $2`, tenant, meter))
	return
}

// handleEcReqOnl runs the EC_REQ_ONL handler with a message that has the given responseData entries
// ("meter:code" pairs) and no meter and no meterList.
func handleEcReqOnl(t *testing.T, tenant, ecId string, code model.EbMsMessageType, protocol model.EdaProtocol, entries ...string) model.SubscribeMessage {
	t.Helper()
	var rd []string
	for _, e := range entries {
		m, c, _ := strings.Cut(e, ":")
		rd = append(rd, fmt.Sprintf(`{"meteringPoint":"%s","responseCode":[%s]}`, m, c))
	}
	msg := model.SubscribeMessage{MessageCode: code, Protocol: protocol, Tenant: tenant}
	require.NoError(t, json.Unmarshal([]byte(fmt.Sprintf(`{"conversationId":"RC000261202612060000000000000261","messageId":"AT003000202612060000000000000261","sender":"AT003000","receiver":"%s","messageCode":"%s","requestId":"F261","ecId":"%s","responseData":[%s]}`,
		tenant, code, ecId, strings.Join(rd, ","))), &msg.Payload))
	require.Empty(t, msg.Payload.Meters())
	for _, s := range getSubsriptions(context.Background()) {
		if s.Protocol == protocol {
			s.Handler(msg)
			return msg
		}
	}
	require.Fail(t, "no handler for the protocol")
	return msg
}

// One message, two metering points with different codes: every point gets the outcome of its own code, not the
// outcome of all codes together (backend 261206-mm1).
func TestRegistrationRejection_everyMeteringPointGetsItsOwnCode(t *testing.T) {
	const tenant = "TE000262"
	const ecId = "AT00300000000TC000262000000000001"
	const a, b = "AT0030000000000000000000000262001", "AT0030000000000000000000000262002"
	insertCommunity(t, tenant, ecId, meteringPointRow{a, "INIT", "PENDING"}, meteringPointRow{b, "INIT", "PENDING"})

	// 188 (participation factor, keep-active code and in the invalid codes) and 203 (consent withdrawn, no invalid code)
	msg := handleEcReqOnl(t, tenant, ecId, model.EBMS_ONLINE_REG_REJECTION, model.EC_REQ_ONL, a+":188", b+":203")

	got := meteringPointOf(t, tenant, a)
	assert.Equal(t, string(model.INVALID), got.State)
	require.NotNil(t, got.Code)
	assert.Equal(t, int16(188), *got.Code)
	got = meteringPointOf(t, tenant, b)
	assert.Equal(t, string(model.REJECTED), got.State)
	require.NotNil(t, got.Code)
	assert.Equal(t, int16(203), *got.Code)
	assert.Equal(t, 1, historyRows(t, tenant, msg.Payload.ConversationId))
}
