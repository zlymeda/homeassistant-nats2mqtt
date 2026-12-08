package executor

import (
	"encoding/json"
	"fmt"

	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

// AddEvent returns the func that fires the event once; attrs become the event's attributes in HA.
func (s *EntityRegistry) AddEvent(e *entity.Event) func(eventType string, attrs entity.Attrs) error {
	meta := observable.NewMapped(e.Meta, func(i entity.EventMeta) entity.Metadata { return i })
	s.register(entity.Entity{Meta: meta})

	return func(eventType string, attrs entity.Attrs) error {
		payload := entity.Attrs{}
		for k, v := range attrs {
			payload[k] = v
		}
		payload["event_type"] = eventType
		data, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("event %s: %w", eventType, err)
		}
		// Plain publish, not retained: a retained event would fire again whenever HA reconnects.
		return s.nc.Publish(s.fullTopic(meta.Current(), entity.EventStateTopic), data)
	}
}
