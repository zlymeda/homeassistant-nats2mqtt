package executor

import (
	"encoding/json"
	"fmt"

	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

func (s *EntityRegistry) AddAlarm(e *entity.Alarm) error {
	alarmMeta := observable.NewMapped(e.Meta, func(i entity.Meta) entity.Metadata {
		meta := entity.AlarmMeta{
			Meta: i,
		}

		meta.SupportedFeatures.AddIfNotNull(e.ArmAway, entity.AlarmFeatureArmAway)
		meta.SupportedFeatures.AddIfNotNull(e.ArmHome, entity.AlarmFeatureArmHome)
		meta.SupportedFeatures.AddIfNotNull(e.ArmNight, entity.AlarmFeatureArmNight)
		meta.SupportedFeatures.AddIfNotNull(e.ArmVacation, entity.AlarmFeatureArmVacation)
		meta.SupportedFeatures.AddIfNotNull(e.ArmCustomBypass, entity.AlarmFeatureArmCustomBypass)

		return meta
	})

	s.register(entity.Entity{
		Meta: alarmMeta,
		State: observable.NewMapped(e.State, func(i entity.AlarmState) string {
			return string(i)
		}),
		Attributes: e.Attributes,
	})

	commands := map[string]func(code string) error{
		"ARM_AWAY":          e.ArmAway,
		"ARM_HOME":          e.ArmHome,
		"ARM_NIGHT":         e.ArmNight,
		"ARM_VACATION":      e.ArmVacation,
		"ARM_CUSTOM_BYPASS": e.ArmCustomBypass,
		"DISARM":            e.Disarm,
	}

	cmdTopic := s.fullTopic(alarmMeta.Current(), entity.CommandTopic)
	return s.monitorCommandsLogged(cmdTopic, func(payload []byte) string { return parseAlarmCommand(payload).Action }, func(payload []byte) error {
		cmd := parseAlarmCommand(payload)
		fce := commands[cmd.Action]
		if fce == nil {
			return fmt.Errorf("alarm command not bound: %s", cmd.Action)
		}
		return fce(cmd.Code)
	})
}

// parseAlarmCommand also accepts the bare action HA sent before the entity advertised a command template.
func parseAlarmCommand(payload []byte) entity.AlarmCommand {
	var cmd entity.AlarmCommand
	if json.Unmarshal(payload, &cmd) != nil || cmd.Action == "" {
		return entity.AlarmCommand{Action: string(payload)}
	}
	return cmd
}
