package executor

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

func TestEventDiscoveryAndFire(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	meta := entity.EventMeta{Meta: entity.Meta{Id: "keypad", Name: "Keypad"}, EventTypes: []string{"disarm", "duress"}}
	fire := reg.AddEvent(&entity.Event{Meta: observable.NewSingle(meta)})

	var d struct {
		Cmps map[string]map[string]any `json:"cmps"`
	}
	if err := json.Unmarshal(captureDiscovery(t, nc, reg), &d); err != nil {
		t.Fatal(err)
	}
	got := d.Cmps["event."+testDeviceID+"_keypad"]
	if got["p"] != "event" || !reflect.DeepEqual(got["evt_typ"], []any{"disarm", "duress"}) {
		t.Fatalf("discovery = %#v", got)
	}
	stat, _ := got["stat_t"].(string)
	if stat == "" {
		t.Fatalf("no stat_t in %#v", got)
	}

	sub, err := nc.SubscribeSync(reg.fullTopic(meta, "stat"))
	if err != nil {
		t.Fatal(err)
	}
	if err := fire("duress", entity.Attrs{"user": 2}); err != nil {
		t.Fatal(err)
	}
	msg, err := sub.NextMsg(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(msg.Data, &payload); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(payload, map[string]any{"event_type": "duress", "user": float64(2)}) {
		t.Errorf("payload = %s", msg.Data)
	}
	if msg.Header.Get(retainHeader) != "" {
		t.Error("an event must not be retained, or HA would fire it again after a restart")
	}
}

func TestEventIsNotReplayedOnPublishStates(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	meta := entity.EventMeta{Meta: entity.Meta{Id: "keypad", Name: "Keypad"}, EventTypes: []string{"duress"}}
	fire := reg.AddEvent(&entity.Event{Meta: observable.NewSingle(meta)})
	if err := fire("duress", nil); err != nil {
		t.Fatal(err)
	}

	sub, err := nc.SubscribeSync(reg.fullTopic(meta, "stat"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.PublishStates(); err != nil {
		t.Fatal(err)
	}
	if msg, err := sub.NextMsg(300 * time.Millisecond); err == nil {
		t.Fatalf("event replayed after HA restart: %s", msg.Data)
	}
}
