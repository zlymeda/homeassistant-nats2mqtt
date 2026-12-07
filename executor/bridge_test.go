package executor

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestStartRegistersOriginBridgeMapping(t *testing.T) {
	nc, _ := startTestNATS(t)

	sub, err := nc.SubscribeSync("mqtt.$BRIDGE.register")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go New(ctx, Origin{Name: originName}, nc).Start()

	msg, err := sub.NextMsg(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(msg.Data, &got); err != nil {
		t.Fatal(err)
	}
	if got["mqtt_filter"] != "test-origin/#" || got["nats_subject"] != "test-origin.>" {
		t.Fatalf("got %v", got)
	}
}
