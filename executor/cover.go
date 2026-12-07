package executor

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

func (s *EntityRegistry) AddCover(e *entity.Cover) error {
	coverMeta := observable.NewMapped(e.Meta, func(i entity.Meta) entity.Metadata {
		return entity.CoverMeta{
			Meta:         i,
			SupportStop:  e.Stop != nil,
			SupportOpen:  e.Open != nil,
			SupportClose: e.Close != nil,

			SupportPosition: e.Position != nil || e.SetPosition != nil,
			SupportTilt:     e.Tilt != nil || e.SetTilt != nil,
		}
	})

	s.register(entity.Entity{
		Meta: coverMeta,
		State: observable.NewMapped(e.State, func(i entity.CoverState) string {
			return string(i)
		}),
		Attributes: e.Attributes,
	})

	commands := map[string]func() error{
		"OPEN":  e.Open,
		"CLOSE": e.Close,
		"STOP":  e.Stop,
	}

	s.monitorInt(coverMeta, e.Position, entity.CoverPositionTopic)
	s.monitorInt(coverMeta, e.Tilt, entity.CoverTiltStatusTopic)

	meta := coverMeta.Current()
	cmdTopic := s.fullTopic(meta, entity.CommandTopic)
	err1 := s.monitorCommandsOn(cmdTopic, createCallback("cover", commands))
	err2 := s.monitorStringCmd(meta, percentCmd(e.SetPosition), entity.CoverSetPositionTopic)
	err3 := s.monitorStringCmd(meta, percentCmd(e.SetTilt), entity.CoverTiltCommandTopic)

	return errors.Join(err1, err2, err3)
}

func (s *EntityRegistry) monitorInt(meta observable.Observable[entity.Metadata], obs observable.Observable[int], subTopic string) {
	if obs == nil {
		return
	}
	s.monitorString(meta, observable.NewMapped(obs, strconv.Itoa), subTopic)
}

func percentCmd(set func(int) error) func(string) error {
	if set == nil {
		return nil
	}
	return func(payload string) error {
		v, err := strconv.Atoi(payload)
		if err != nil || v < 0 || v > 100 {
			return fmt.Errorf("invalid percentage %q, want an integer 0..100", payload)
		}
		return set(v)
	}
}
