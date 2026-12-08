package executor

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

func alarmDiscovery(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var d struct {
		Cmps map[string]map[string]any `json:"cmps"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	a, ok := d.Cmps["alarm_control_panel."+testDeviceID+"_house"]
	if !ok {
		t.Fatalf("alarm missing in %s", data)
	}
	return a
}

func TestAlarmDiscoveryForwardsOptionalCode(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newCoverTestRegistry(t, nc, testDevice())
	if err := reg.AddAlarm(&entity.Alarm{
		Meta:    observable.NewSingle(entity.Meta{Id: "house", Name: "House"}),
		State:   observable.NewSingle(entity.AlarmStateDisarmed),
		ArmAway: func(string) error { return nil },
		Disarm:  func(string) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}

	got := alarmDiscovery(t, captureDiscovery(t, nc, reg))
	want := map[string]any{
		"cmd_tpl":     `{"action":"{{ action }}","code":{{ (code or '') | tojson }}}`,
		"cod_arm_req": false,
		"cod_dis_req": false,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %#v, want %#v", k, got[k], v)
		}
	}
	if code, ok := got["code"]; ok {
		t.Errorf("code = %#v: HA would ask for a code in the UI", code)
	}
}

func TestAlarmCommandPassesCode(t *testing.T) {
	tests := []struct {
		name     string
		payload  string
		wantCode string
	}{
		{"code from template", `{"action":"DISARM","code":"wewe"}`, "wewe"},
		{"no code", `{"action":"DISARM","code":""}`, ""},
		{"plain payload", `DISARM`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nc, _ := startTestNATS(t)
			reg := newCoverTestRegistry(t, nc, testDevice())
			got := make(chan string, 1)
			if err := reg.AddAlarm(&entity.Alarm{
				Meta:   observable.NewSingle(entity.Meta{Id: "house", Name: "House"}),
				State:  observable.NewSingle(entity.AlarmStateArmedAway),
				Disarm: func(code string) error { got <- code; return nil },
			}); err != nil {
				t.Fatal(err)
			}
			if err := nc.Publish(reg.fullTopic(entity.AlarmMeta{Meta: entity.Meta{Id: "house"}}, entity.CommandTopic), []byte(tt.payload)); err != nil {
				t.Fatal(err)
			}
			select {
			case code := <-got:
				if code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("disarm not called")
			}
		})
	}
}
