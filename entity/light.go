package entity

import "github.com/zlymeda/homeassistant-nats2mqtt/observable"

var _ Metadata = LightMeta{}

type LightMeta struct {
	Meta

	Brightness bool
	ColorTemp  bool
	MinKelvin  int
	MaxKelvin  int
}

func (l LightMeta) GetId() string {
	return l.Id
}

func (l LightMeta) GetName() string {
	return l.Name
}

func (l LightMeta) GetExtraTopics() []string {
	return []string{CommandTopic}
}

func (l LightMeta) ToHaDiscovery(dev Device) map[string]any {
	result := l.Meta.ToHaDiscovery(dev, "light")

	result["schema"] = "json"
	result["brightness"] = l.Brightness
	result["brightness_scale"] = 100
	result["supported_color_modes"] = []string{l.colorMode()}

	if l.ColorTemp {
		result["color_temp_kelvin"] = true
		if l.MinKelvin != 0 {
			result["min_kelvin"] = l.MinKelvin
		}
		if l.MaxKelvin != 0 {
			result["max_kelvin"] = l.MaxKelvin
		}
	}

	return result
}

func (l LightMeta) colorMode() string {
	if l.ColorTemp {
		return "color_temp"
	}
	return "brightness"
}

// Payload is the HA json schema state; color_temp is in kelvin because
// discovery sets color_temp_kelvin.
func (l LightMeta) Payload(s LightState) map[string]any {
	state := "OFF"
	if s.On {
		state = "ON"
	}

	payload := map[string]any{
		"state":      state,
		"brightness": s.Brightness,
		"color_mode": l.colorMode(),
	}
	if l.ColorTemp {
		payload["color_temp"] = s.ColorTemp
	}

	return payload
}

type LightState struct {
	On         bool
	Brightness int // 0-100
	ColorTemp  int // kelvin
}

type LightCommand struct {
	State      *string `json:"state"`
	Brightness *int    `json:"brightness"`
	ColorTemp  *int    `json:"color_temp"`
}

type Light struct {
	Meta       observable.Observable[LightMeta]
	State      observable.Observable[LightState]
	Attributes observable.Observable[Attrs]

	Set func(LightCommand) error
}
