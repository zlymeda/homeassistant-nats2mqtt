package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/nats-io/nats.go"
	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

// retainHeader is read by the NATS to MQTT bridge, which publishes the message
// with the MQTT retain flag set.
const retainHeader = "X-MQTT-Retain"

type EntityRegistry struct {
	ctx    context.Context
	nc     *nats.Conn
	device entity.Device

	mutex sync.Mutex

	cmdMutex sync.Mutex
	commands sync.WaitGroup

	entities []entity.Entity

	topicPrefix    string
	rawStatePrefix string

	publishState []func() error
	origin       Origin

	stateUpdated func()
}

func NewEntityRegistry(ctx context.Context, nc *nats.Conn, device entity.Device, origin Origin, topicPrefix string, rawStatePrefix string) *EntityRegistry {
	return &EntityRegistry{
		ctx:            ctx,
		nc:             nc,
		device:         device,
		topicPrefix:    topicPrefix,
		rawStatePrefix: rawStatePrefix,
		origin:         origin,
		stateUpdated:   func() {},
	}
}

func (s *EntityRegistry) PublishDiscovery() error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	devId := s.device.Id

	entities := map[string]map[string]any{}
	for _, v := range s.entities {
		meta := v.Meta.Current()

		values := meta.ToHaDiscovery(s.device)

		if v.State != nil {
			values["stat_t"] = natsTopicToMqtt(s.stateTopic(meta))
		}
		if v.Attributes != nil {
			values["json_attr_t"] = natsTopicToMqtt(s.attrsTopic(meta))
		}

		for _, topic := range meta.GetExtraTopics() {
			values[topic+"_t"] = natsTopicToMqtt(s.fullTopic(meta, topic))
		}

		platform, _ := values["p"].(string)
		uniqueId, _ := values["uniq_id"].(string)

		path := fmt.Sprintf("%s.%s", platform, uniqueId)
		entities[path] = values
	}

	discovery := Discovery{
		Device:   s.device,
		Origin:   s.origin,
		Entities: entities,
	}
	for _, subject := range s.device.Availability {
		discovery.Availability = append(discovery.Availability, Availability{Topic: natsTopicToMqtt(subject)})
	}
	if len(discovery.Availability) > 0 {
		discovery.AvailabilityMode = "all"
	}

	cfg, err := json.Marshal(discovery)

	if err != nil {
		return fmt.Errorf("failed to marshal JSON device %s config: %w", devId, err)
	}

	// <discovery_prefix>/<component>/[<node_id>/]<object_id>/config
	configTopic := Topic("homeassistant", "device", s.origin.Name, devId, "config")
	// Retained, so Home Assistant rebuilds the entities after its own restart
	// without waiting for this service to announce them again.
	err = s.nc.PublishMsg(&nats.Msg{
		Subject: configTopic,
		Data:    cfg,
		Header:  nats.Header{retainHeader: []string{"true"}},
	})
	if err != nil {
		return fmt.Errorf("failed to publish device %s config: %w", devId, err)
	}

	return nil
}

// PublishStates publishes the current state of all entities.
// Must be called while holding Service.mutex to protect the devices map,
// and acquires EntityRegistry.mutex internally to protect publishState.
func (s *EntityRegistry) PublishStates() error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	var errs error
	for _, publish := range s.publishState {
		errs = errors.Join(errs, publish())
	}

	return errs
}

func (s *EntityRegistry) monitorDiscovery(e entity.Entity) {
	changes := e.Meta.Changes()
	if changes == nil {
		return
	}

	go func() {
		for {
			select {
			case <-s.ctx.Done():
				return

			case <-changes:
				if err := s.PublishDiscovery(); err != nil {
					slog.Error("publishing discovery failed",
						slog.String("device.id", s.device.Id),
						slog.String("device.name", s.device.Name),
						slog.Any("error", err),
					)
				}
			}
		}
	}()
}

func (s *EntityRegistry) monitorState(e entity.Entity) {
	state := e.State
	if state == nil {
		return
	}

	meta := e.Meta

	monitorObservable(s, meta, state, func(state string) error {
		currentMeta := meta.Current()
		topic := s.stateTopic(currentMeta)
		err := s.nc.Publish(topic, []byte(state))
		if err != nil {
			return fmt.Errorf("error publishing new state for %s: %w", currentMeta.GetName(), err)
		}
		if err := s.publishRaw(currentMeta, "state", []byte(state)); err != nil {
			return fmt.Errorf("error publishing raw state for %s: %w", currentMeta.GetName(), err)
		}
		return nil
	})
}

func (s *EntityRegistry) monitorAttributes(e entity.Entity) {
	attributes := e.Attributes
	if attributes == nil {
		return
	}

	meta := e.Meta

	monitorObservable(s, meta, attributes, func(state entity.Attrs) error {
		currentMeta := meta.Current()
		topic := s.attrsTopic(currentMeta)
		res, err := json.Marshal(state)
		if err != nil {
			return fmt.Errorf("error marshalling new attrs for %s: %w", currentMeta.GetName(), err)
		}

		err = s.nc.Publish(topic, res)
		if err != nil {
			return fmt.Errorf("error publishing new attrs for %s: %w", currentMeta.GetName(), err)
		}
		if err := s.publishRaw(currentMeta, "attrs", res); err != nil {
			return fmt.Errorf("error publishing raw attrs for %s: %w", currentMeta.GetName(), err)
		}

		return nil
	})
}

func (s *EntityRegistry) stateTopic(meta entity.Metadata) string {
	return s.fullTopic(meta, "state")
}

func (s *EntityRegistry) attrsTopic(meta entity.Metadata) string {
	return s.fullTopic(meta, "attrs")
}

func (s *EntityRegistry) fullTopic(meta entity.Metadata, subTopic string) string {
	platform, _ := meta.ToHaDiscovery(s.device)["p"].(string)
	return Topic(s.topicPrefix, platform, meta.GetId(), subTopic)
}

func (s *EntityRegistry) rawTopic(meta entity.Metadata, subTopic string) string {
	platform, _ := meta.ToHaDiscovery(s.device)["p"].(string)
	return Topic(s.rawStatePrefix, s.origin.Name, s.device.Id, platform, meta.GetId(), subTopic)
}

func (s *EntityRegistry) publishRaw(meta entity.Metadata, subTopic string, data []byte) error {
	if s.rawStatePrefix == "" {
		return nil
	}
	return s.nc.Publish(s.rawTopic(meta, subTopic), data)
}

func (s *EntityRegistry) register(e entity.Entity) {
	s.mutex.Lock()
	s.entities = append(s.entities, e)
	s.mutex.Unlock()

	// Not under the mutex: monitorObservable takes it to append to publishState.
	s.monitorState(e)
	s.monitorAttributes(e)
	s.monitorDiscovery(e)
	s.stateUpdated()
}

func monitorObservable[T any](s *EntityRegistry, meta observable.Observable[entity.Metadata], obs observable.Observable[T], publish func(state T) error) {
	s.mutex.Lock()
	s.publishState = append(s.publishState, func() error {
		return publish(obs.Current())
	})
	s.mutex.Unlock()

	monitorChanges(s, meta, obs, publish)
}

func monitorChanges[T any](s *EntityRegistry, meta observable.Observable[entity.Metadata], obs observable.Observable[T], publish func(state T) error) {
	changes := obs.Changes()
	if changes == nil {
		return
	}

	go func() {
		for {
			select {
			case <-s.ctx.Done():
				return

			case <-changes:
				// A full buffer drops the newest notification, so the received value can be stale; Current() is never behind.
				latest := obs.Current()
				currentMeta := meta.Current()
				err := publish(latest)
				if err != nil {
					slog.Error("error publishing",
						slog.String("name", currentMeta.GetName()),
						slog.Any("value", latest),
						slog.Any("err", err),
					)
				}
			}
		}
	}()
}

func natsTopicToMqtt(topic string) string {
	return strings.ReplaceAll(topic, ".", "/")
}
