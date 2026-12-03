package mqttclient

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"at.ourproject/vfeeg-backend/model"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/jjeffery/civil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/guregu/null.v4"
)

// platform#297: grid operators reject an ANFORDERUNG_CPF with several metering points, so every metering point gets
// its own request, also when several share a grid operator.
func TestChangePartitionFactorSendsOneRequestPerMeteringPoint(t *testing.T) {
	broker, _ := Broker().Init(newMockClient)

	var mu sync.Mutex
	var sent []model.EbmsMessage
	var wg sync.WaitGroup
	wg.Add(3)
	broker.(*MessageBroker).cl.Subscribe("eda/request", 1, func(c mqtt.Client, m mqtt.Message) {
		var msg model.EbmsMessage
		require.NoError(t, json.Unmarshal(m.Payload(), &msg))
		mu.Lock()
		sent = append(sent, msg)
		mu.Unlock()
		wg.Done()
	})

	eeg := &model.Eeg{Id: "TE000001", Area: "BEG", CommunityId: "TE00000001212000012121", GridOperator: "TT009999",
		RcNumber: "RC100130", AllocationMode: "DYNAMIC"}
	meter := func(id, grid string, factor int) *model.ChangePartitionFactorRequest {
		return &model.ChangePartitionFactorRequest{MeteringPoint: id, Direction: "CONSUMPTION",
			GridOperatorId: null.StringFrom(grid), Activation: civil.Today(), PartFact: factor}
	}
	require.NoError(t, ChangePartitionFactor(eeg, []*model.ChangePartitionFactorRequest{
		meter("AT0000000000000000000000000000001", "TT009999", 10),
		meter("AT0000000000000000000000000000002", "TT009999", 20),
		meter("AT0000000000000000000000000000003", "TT008888", 30),
	}))

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("not all requests were sent")
	}

	mu.Lock()
	defer mu.Unlock()
	got := map[string]model.EbmsMessage{}
	for _, msg := range sent {
		assert.Equal(t, model.EBMS_REQ_CHANGE_PARTFACT, msg.MessageCode)
		require.Len(t, msg.MeterList, 1)
		got[msg.MeterList[0].MeteringPoint] = msg
	}
	require.Len(t, got, 3)
	assert.Equal(t, "TT009999", got["AT0000000000000000000000000000001"].Receiver)
	assert.Equal(t, 10, got["AT0000000000000000000000000000001"].MeterList[0].PartFact)
	assert.Equal(t, "TT009999", got["AT0000000000000000000000000000002"].Receiver)
	assert.Equal(t, 20, got["AT0000000000000000000000000000002"].MeterList[0].PartFact)
	assert.Equal(t, "TT008888", got["AT0000000000000000000000000000003"].Receiver)
	assert.Equal(t, 30, got["AT0000000000000000000000000000003"].MeterList[0].PartFact)
}
