package entity

import (
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

var _ Metadata = EventMeta{}

// EventStateTopic is not the registry's state topic: that one is replayed after every HA restart.
const EventStateTopic = "stat"

type EventMeta struct {
	Meta

	EventTypes []string
}

func (e EventMeta) GetId() string            { return e.Id }
func (e EventMeta) GetName() string          { return e.Name }
func (e EventMeta) GetExtraTopics() []string { return []string{EventStateTopic} }

func (e EventMeta) ToHaDiscovery(dev Device) map[string]any {
	result := e.Meta.ToHaDiscovery(dev, "event")
	result["evt_typ"] = e.EventTypes
	return result
}

type Event struct {
	Meta observable.Observable[EventMeta]
}
