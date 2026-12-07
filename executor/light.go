package executor

import (
	"encoding/json"
	"fmt"

	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

func (s *EntityRegistry) AddLight(e *entity.Light) error {
	lightMeta := observable.NewMapped(e.Meta, func(i entity.LightMeta) entity.Metadata {
		return i
	})

	s.register(entity.Entity{
		Meta: lightMeta,
		State: observable.NewMapped(e.State, func(i entity.LightState) string {
			// A map of string, bool and int values always marshals.
			data, _ := json.Marshal(e.Meta.Current().Payload(i))
			return string(data)
		}),
		Attributes: e.Attributes,
	})

	cmdTopic := s.fullTopic(lightMeta.Current(), entity.CommandTopic)
	return s.monitorCommandsOn(cmdTopic, func(payload []byte) error {
		var cmd entity.LightCommand
		if err := json.Unmarshal(payload, &cmd); err != nil {
			return fmt.Errorf("invalid light command: %w", err)
		}
		return e.Set(cmd)
	})
}
