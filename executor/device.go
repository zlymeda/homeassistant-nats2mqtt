package executor

import "github.com/zlymeda/homeassistant-nats2mqtt/entity"

type Discovery struct {
	Device entity.Device `json:"dev"`
	Origin Origin        `json:"o"`

	Availability     []Availability `json:"avty,omitempty"`
	AvailabilityMode string         `json:"avty_mode,omitempty"`

	Entities map[string]map[string]any `json:"cmps"`
}

type Availability struct {
	Topic string `json:"t"`
}

type Origin struct {
	Name            string `json:"name"`
	SoftwareVersion string `json:"sw"`
}

func (s *Service) AddDevice(device entity.Device) *EntityRegistry {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.devices[device.Id] = &EntityRegistry{
		ctx:            s.ctx,
		nc:             s.nc,
		device:         device,
		topicPrefix:    Topic(s.origin.Name, device.Id),
		origin:         s.origin,
		rawStatePrefix: s.rawStatePrefix,
		stateUpdated: func() {
			s.stateUpdated()
		},
	}

	s.stateUpdated()

	return s.devices[device.Id]
}

func (s *Service) stateUpdated() {
	select {
	case s.updates <- struct{}{}:
	default:
	}
}
