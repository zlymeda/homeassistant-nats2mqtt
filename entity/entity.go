package entity

import (
	"fmt"

	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

const (
	CommandTopic = `cmd`
)

type Attrs map[string]any

type Metadata interface {
	GetId() string
	GetName() string
	GetExtraTopics() []string
	ToHaDiscovery(dev Device) map[string]any
}

type Entity struct {
	Meta       observable.Observable[Metadata]
	State      observable.Observable[string]
	Attributes observable.Observable[Attrs]
}

type Meta struct {
	Id             string
	Name           string
	ObjectId       string
	UniqueId       string
	DeviceClass    DeviceClass
	StateClass     StateClass
	Icon           string
	Unit           string
	EntityCategory Category
}

func (m Meta) GetId() string            { return m.Id }
func (m Meta) GetName() string          { return m.Name }
func (m Meta) GetExtraTopics() []string { return nil }

func (m Meta) ToHaDiscovery(dev Device, platform string) map[string]any {
	objectId := m.ObjectId
	if objectId == "" {
		objectId = fmt.Sprintf("%s_%s", dev.Name, m.Id)
	}
	uniqueId := m.UniqueId
	if uniqueId == "" {
		uniqueId = fmt.Sprintf("%s_%s", dev.Id, m.Id)
	}

	result := map[string]any{
		"p":       platform,
		"name":    m.Name,
		"obj_id":  objectId,
		"uniq_id": uniqueId,
	}
	// null makes HA name the entity after its device alone; "" would give "<device> " or a doubled name.
	if m.Name == "" {
		result["name"] = nil
	}

	// Home Assistant 2025.10 replaced object_id with default_entity_id; obj_id stays for older versions.
	if m.ObjectId != "" {
		result["def_ent_id"] = platform + "." + m.ObjectId
	}
	if m.DeviceClass != "" {
		result["dev_cla"] = m.DeviceClass
	}
	if m.Icon != "" {
		result["ic"] = m.Icon
	}
	if m.Unit != "" {
		result["unit_of_meas"] = m.Unit
	}
	if m.StateClass != "" {
		result["stat_cla"] = m.StateClass
	}
	if m.EntityCategory != "" {
		result["ent_cat"] = m.EntityCategory
	}

	return result
}
