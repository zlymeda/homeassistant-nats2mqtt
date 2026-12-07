package executor

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

const coverGolden = `{"dev":{"ids":"test-vehicle-001","name":"Office","mf":"Somfy","mdl":"Blind","mdl_id":"io:Blind","sn":"123","sw":"1.0","hw":"2.0"},"o":{"name":"test-origin","sw":"0.1"},"cmps":{"cover.test-vehicle-001_blind":{"cmd_t":"test-origin/test-vehicle/cover/blind/cmd","def_ent_id":"cover.office_blind","dev_cla":"blind","ic":"mdi:blinds","json_attr_t":"test-origin/test-vehicle/cover/blind/attrs","name":"Blind","obj_id":"office_blind","p":"cover","pl_stop":null,"stat_t":"test-origin/test-vehicle/cover/blind/state","uniq_id":"test-vehicle-001_blind"}}}`

func newCoverTestRegistry(t *testing.T, nc *nats.Conn, device entity.Device) *EntityRegistry {
	t.Helper()
	reg := newTestRegistry(t, nc)
	reg.device = device
	reg.origin = Origin{Name: originName, SoftwareVersion: "0.1"}
	return reg
}

func testDevice() entity.Device {
	return entity.Device{
		Id:              testDeviceID,
		DisplayName:     "Office",
		Name:            deviceName,
		Manufacturer:    "Somfy",
		Model:           "Blind",
		ModelId:         "io:Blind",
		SerialNumber:    "123",
		SoftwareVersion: "1.0",
		HardwareVersion: "2.0",
	}
}

func baseCover() *entity.Cover {
	return &entity.Cover{
		Meta: observable.NewSingle(entity.Meta{
			Id:          "blind",
			Name:        "Blind",
			ObjectId:    "office_blind",
			DeviceClass: "blind",
			Icon:        "mdi:blinds",
		}),
		State:      observable.NewSingle(entity.CoverStateOpen),
		Attributes: observable.NewSingle(entity.Attrs{"a": 1}),
		Open:       func() error { return nil },
		Close:      func() error { return nil },
	}
}

func captureDiscovery(t *testing.T, nc *nats.Conn, reg *EntityRegistry) []byte {
	t.Helper()
	sub, err := nc.SubscribeSync(Topic("homeassistant", "device", reg.origin.Name, reg.device.Id, "config"))
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Unsubscribe()
	if err := reg.PublishDiscovery(); err != nil {
		t.Fatal(err)
	}
	msg, err := sub.NextMsg(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return msg.Data
}

func coverDiscovery(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var d struct {
		Cmps map[string]map[string]any `json:"cmps"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	c, ok := d.Cmps["cover."+testDeviceID+"_blind"]
	if !ok {
		t.Fatalf("cover missing in %s", data)
	}
	return c
}

func TestCoverDiscovery_Unchanged(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	if err := reg.AddCover(baseCover()); err != nil {
		t.Fatal(err)
	}

	got := string(captureDiscovery(t, nc, reg))
	if got != coverGolden {
		t.Fatalf("discovery changed\n got: %s\nwant: %s", got, coverGolden)
	}
}

func TestCoverDiscovery_PositionTilt(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	c := baseCover()
	c.Position = observable.NewSingle(30)
	c.SetPosition = func(int) error { return nil }
	c.Tilt = observable.NewSingle(40)
	c.SetTilt = func(int) error { return nil }
	if err := reg.AddCover(c); err != nil {
		t.Fatal(err)
	}

	got := coverDiscovery(t, captureDiscovery(t, nc, reg))
	want := map[string]string{
		"pos_t":         "test-origin/test-vehicle/cover/blind/pos",
		"set_pos_t":     "test-origin/test-vehicle/cover/blind/set_pos",
		"tilt_status_t": "test-origin/test-vehicle/cover/blind/tilt_status",
		"tilt_cmd_t":    "test-origin/test-vehicle/cover/blind/tilt_cmd",
		"cmd_t":         "test-origin/test-vehicle/cover/blind/cmd",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %s", k, got[k], v)
		}
	}
}

func TestCoverDiscovery_PositionOnly(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	c := baseCover()
	c.Position = observable.NewSingle(30)
	c.SetPosition = func(int) error { return nil }
	if err := reg.AddCover(c); err != nil {
		t.Fatal(err)
	}

	got := coverDiscovery(t, captureDiscovery(t, nc, reg))
	if _, ok := got["pos_t"]; !ok {
		t.Error("pos_t missing")
	}
	for _, k := range []string{"tilt_status_t", "tilt_cmd_t"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s present without tilt", k)
		}
	}
}

func TestCover_SetPositionCommand(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	got := make(chan int, 4)
	c := baseCover()
	c.Position = observable.NewSingle(0)
	c.SetPosition = func(v int) error { got <- v; return nil }
	if err := reg.AddCover(c); err != nil {
		t.Fatal(err)
	}

	subject := "test-origin.test-vehicle.cover.blind.set_pos"
	for _, p := range []string{"abc", "-1", "101", "42.5", "42"} {
		if err := nc.Publish(subject, []byte(p)); err != nil {
			t.Fatal(err)
		}
	}

	select {
	case v := <-got:
		if v != 42 {
			t.Fatalf("SetPosition(%d), want 42", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SetPosition not called")
	}
	select {
	case v := <-got:
		t.Fatalf("unexpected SetPosition(%d)", v)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestCover_SetTiltCommand(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	got := make(chan int, 4)
	c := baseCover()
	c.Tilt = observable.NewSingle(0)
	c.SetTilt = func(v int) error { got <- v; return nil }
	if err := reg.AddCover(c); err != nil {
		t.Fatal(err)
	}

	subject := "test-origin.test-vehicle.cover.blind.tilt_cmd"
	for _, p := range []string{"200", "0"} {
		if err := nc.Publish(subject, []byte(p)); err != nil {
			t.Fatal(err)
		}
	}

	select {
	case v := <-got:
		if v != 0 {
			t.Fatalf("SetTilt(%d), want 0", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SetTilt not called")
	}
	select {
	case v := <-got:
		t.Fatalf("unexpected SetTilt(%d)", v)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestCover_PublishesPosition(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	pos := observable.NewSimple(context.Background(), 33)
	c := baseCover()
	c.Position = pos
	c.Tilt = observable.NewSingle(34)
	if err := reg.AddCover(c); err != nil {
		t.Fatal(err)
	}

	posSub, err := nc.SubscribeSync("test-origin.test-vehicle.cover.blind.pos")
	if err != nil {
		t.Fatal(err)
	}
	tiltSub, err := nc.SubscribeSync("test-origin.test-vehicle.cover.blind.tilt_status")
	if err != nil {
		t.Fatal(err)
	}

	if err := reg.PublishStates(); err != nil {
		t.Fatal(err)
	}
	expectMsg(t, posSub, "33")
	expectMsg(t, tiltSub, "34")

	pos.Change(80)
	expectMsg(t, posSub, "80")
}

func TestDeviceAvailability(t *testing.T) {
	nc, _ := startTestNATS(t)
	dev := testDevice()
	dev.Availability = []string{"somfy.availability", "somfy.123.availability"}
	reg := newCoverTestRegistry(t, nc, dev)
	if err := reg.AddCover(baseCover()); err != nil {
		t.Fatal(err)
	}

	data := captureDiscovery(t, nc, reg)
	var d struct {
		Dev  map[string]any    `json:"dev"`
		Avty []json.RawMessage `json:"avty"`
		Mode string            `json:"avty_mode"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	avty := make([]string, len(d.Avty))
	for i, a := range d.Avty {
		avty[i] = string(a)
	}
	want := `{"t":"somfy/availability"},{"t":"somfy/123/availability"}`
	if strings.Join(avty, ",") != want {
		t.Errorf("avty = %s, want %s", strings.Join(avty, ","), want)
	}
	if d.Mode != "all" {
		t.Errorf("avty_mode = %q, want all", d.Mode)
	}
	if _, ok := d.Dev["Availability"]; ok {
		t.Error("Availability leaked into dev")
	}
}

func expectMsg(t *testing.T, sub *nats.Subscription, want string) {
	t.Helper()
	msg, err := sub.NextMsg(2 * time.Second)
	if err != nil {
		t.Fatalf("no message on %s: %v", sub.Subject, err)
	}
	if string(msg.Data) != want {
		t.Fatalf("%s = %q, want %q", sub.Subject, msg.Data, want)
	}
}
