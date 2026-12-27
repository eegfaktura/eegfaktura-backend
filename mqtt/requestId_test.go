package mqttclient

import (
	"encoding/json"
	"testing"
	"time"

	"at.ourproject/vfeeg-backend/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// platform#323: eda-xp recognises a request the broker delivers twice by its id, so every request needs one of its
// own, also two with the same content.
func TestEveryRequestHasAnIdOfItsOwn(t *testing.T) {
	payloads := ownBroker(t)
	eeg := &model.Eeg{Id: "TE000001", Area: "LOCAL", CommunityId: "TE00000001212000012121", GridOperator: "TT009999",
		RcNumber: "RC100130", AllocationMode: "DYNAMIC"}
	meter := &model.MeteringPoint{MeteringPoint: "AT0000000000000000000000000000001", Direction: "CONSUMPTION"}

	require.NoError(t, RegistrationForParticipation(eeg, meter, nil))
	require.NoError(t, RegistrationForParticipation(eeg, meter, nil))
	require.NoError(t, RequestingEnergyData(eeg, meter, 1, 2))
	require.NoError(t, RevokeMeteringPoint(eeg, meter, 1, nil))
	require.NoError(t, RequestingMeteringPointList(eeg, "", nil, 1, 2))
	require.NoError(t, ChangePartitionFactor(eeg, []*model.ChangePartitionFactorRequest{
		cpfMeter("AT0000000000000000000000000000001", "TT009999", 10),
		cpfMeter("AT0000000000000000000000000000002", "TT009999", 10),
	}))

	const sent = 7
	ids := map[string]bool{}
	for i := 0; i < sent; i++ {
		select {
		case p := <-payloads:
			var msg model.EbmsMessage
			require.NoError(t, json.Unmarshal(p, &msg))
			assert.NotEmpty(t, msg.RequestId, msg.MessageCode)
			ids[msg.RequestId] = true
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d of %d requests sent", i, sent)
		}
	}
	assert.Len(t, ids, sent)
}
