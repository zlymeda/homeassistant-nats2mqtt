package executor

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

func testLight(meta entity.LightMeta, state observable.Observable[entity.LightState]) *entity.Light {
	return &entity.Light{
		Meta:  observable.NewSingle(meta),
		State: state,
		Set:   func(entity.LightCommand) error { return nil },
	}
}

func lightDiscovery(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var d struct {
		Cmps map[string]map[string]any `json:"cmps"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	l, ok := d.Cmps["light."+testDeviceID+"_pergola"]
	if !ok {
		t.Fatalf("light missing in %s", data)
	}
	return l
}

func TestLightDiscovery(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	meta := entity.LightMeta{
		Meta:       entity.Meta{Id: "pergola", Name: "Pergola"},
		Brightness: true,
		ColorTemp:  true,
		MinKelvin:  2200,
		MaxKelvin:  6500,
	}
	if err := reg.AddLight(testLight(meta, observable.NewSingle(entity.LightState{}))); err != nil {
		t.Fatal(err)
	}

	got := lightDiscovery(t, captureDiscovery(t, nc, reg))
	want := map[string]any{
		"p":                     "light",
		"schema":                "json",
		"brightness":            true,
		"brightness_scale":      float64(100),
		"supported_color_modes": []any{"color_temp"},
		"color_temp_kelvin":     true,
		"min_kelvin":            float64(2200),
		"max_kelvin":            float64(6500),
		"cmd_t":                 "test-origin/test-vehicle/light/pergola/cmd",
		"stat_t":                "test-origin/test-vehicle/light/pergola/state",
	}
	for k, v := range want {
		if !reflect.DeepEqual(got[k], v) {
			t.Errorf("%s = %#v, want %#v", k, got[k], v)
		}
	}
}

func TestLightDiscovery_BrightnessOnly(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	meta := entity.LightMeta{
		Meta:       entity.Meta{Id: "pergola", Name: "Pergola"},
		Brightness: true,
	}
	if err := reg.AddLight(testLight(meta, observable.NewSingle(entity.LightState{}))); err != nil {
		t.Fatal(err)
	}

	got := lightDiscovery(t, captureDiscovery(t, nc, reg))
	if !reflect.DeepEqual(got["supported_color_modes"], []any{"brightness"}) {
		t.Errorf("supported_color_modes = %#v", got["supported_color_modes"])
	}
	for _, k := range []string{"min_kelvin", "max_kelvin", "color_temp_kelvin"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s present without color temp", k)
		}
	}
}

func TestLight_StatePayload(t *testing.T) {
	tests := []struct {
		name  string
		meta  entity.LightMeta
		state entity.LightState
		want  string
	}{
		{
			name:  "color temp",
			meta:  entity.LightMeta{Meta: entity.Meta{Id: "pergola", Name: "Pergola"}, Brightness: true, ColorTemp: true},
			state: entity.LightState{On: true, Brightness: 40, ColorTemp: 2700},
			want:  `{"brightness":40,"color_mode":"color_temp","color_temp":2700,"state":"ON"}`,
		},
		{
			name:  "brightness only",
			meta:  entity.LightMeta{Meta: entity.Meta{Id: "pergola", Name: "Pergola"}, Brightness: true},
			state: entity.LightState{On: false, Brightness: 0, ColorTemp: 2700},
			want:  `{"brightness":0,"color_mode":"brightness","state":"OFF"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nc, _ := startTestNATS(t)
			reg := newCoverTestRegistry(t, nc, testDevice())
			state := observable.NewSimple(context.Background(), tt.state)
			if err := reg.AddLight(testLight(tt.meta, state)); err != nil {
				t.Fatal(err)
			}
			sub, err := nc.SubscribeSync("test-origin.test-vehicle.light.pergola.state")
			if err != nil {
				t.Fatal(err)
			}
			if err := reg.PublishStates(); err != nil {
				t.Fatal(err)
			}
			expectMsg(t, sub, tt.want)
		})
	}
}

func TestLight_StateChangePublished(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	meta := entity.LightMeta{Meta: entity.Meta{Id: "pergola", Name: "Pergola"}, Brightness: true}
	state := observable.NewSimple(context.Background(), entity.LightState{})
	if err := reg.AddLight(testLight(meta, state)); err != nil {
		t.Fatal(err)
	}
	sub, err := nc.SubscribeSync("test-origin.test-vehicle.light.pergola.state")
	if err != nil {
		t.Fatal(err)
	}

	state.Change(entity.LightState{On: true, Brightness: 70})
	expectMsg(t, sub, `{"brightness":70,"color_mode":"brightness","state":"ON"}`)
}

func TestLight_Command(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	got := make(chan entity.LightCommand, 4)
	l := testLight(entity.LightMeta{Meta: entity.Meta{Id: "pergola", Name: "Pergola"}, Brightness: true}, observable.NewSingle(entity.LightState{}))
	l.Set = func(c entity.LightCommand) error { got <- c; return nil }
	if err := reg.AddLight(l); err != nil {
		t.Fatal(err)
	}

	subject := "test-origin.test-vehicle.light.pergola.cmd"
	for _, p := range []string{`not json`, `{"state":"ON","brightness":55}`} {
		if err := nc.Publish(subject, []byte(p)); err != nil {
			t.Fatal(err)
		}
	}

	select {
	case c := <-got:
		if c.State == nil || *c.State != "ON" {
			t.Errorf("State = %v, want ON", c.State)
		}
		if c.Brightness == nil || *c.Brightness != 55 {
			t.Errorf("Brightness = %v, want 55", c.Brightness)
		}
		if c.ColorTemp != nil {
			t.Errorf("ColorTemp = %v, want nil", *c.ColorTemp)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Set not called")
	}
	select {
	case c := <-got:
		t.Fatalf("unexpected Set(%+v)", c)
	case <-time.After(200 * time.Millisecond):
	}
}
