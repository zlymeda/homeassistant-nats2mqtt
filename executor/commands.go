package executor

import (
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"
)

func (s *EntityRegistry) monitorCommandsOn(cmdTopic string, callback func([]byte) error) error {
	return s.monitorCommandsLogged(cmdTopic, func(payload []byte) string { return string(payload) }, callback)
}

// monitorCommandsLogged logs each command as describe renders it, so a payload carrying a secret stays out of the logs.
func (s *EntityRegistry) monitorCommandsLogged(cmdTopic string, describe func([]byte) string, callback func([]byte) error) error {
	sub, err := s.nc.Subscribe(cmdTopic, func(msg *nats.Msg) {
		cmd := describe(msg.Data)

		if !s.trackCommand() {
			slog.Warn("command dropped, service stopping", slog.String("topic", cmdTopic), slog.String("cmd", cmd))
			return
		}

		slog.Info("command", slog.String("topic", cmdTopic), slog.String("cmd", cmd))

		// Inline: NATS delivers one subscription's messages in order, so a later command never overtakes an earlier one.
		defer s.commands.Done()
		if err := callback(msg.Data); err != nil {
			slog.Warn("command failed",
				slog.String("cmd", cmd),
				slog.String("type", cmdTopic),
				slog.Any("error", err),
			)
		}

	})

	if err != nil {
		return err
	}

	go func() {
		<-s.ctx.Done()
		_ = sub.Unsubscribe()
	}()

	return nil
}

func (s *EntityRegistry) trackCommand() bool {
	s.cmdMutex.Lock()
	defer s.cmdMutex.Unlock()
	if s.ctx.Err() != nil {
		return false
	}
	s.commands.Add(1)
	return true
}

// waitCommands holds cmdMutex while waiting so no Add races the Wait; commands
// arriving meanwhile block, then see ctx done and are dropped.
func (s *EntityRegistry) waitCommands() {
	s.cmdMutex.Lock()
	defer s.cmdMutex.Unlock()
	s.commands.Wait()
}

func createCallback(entityType string, callback map[string]func() error) func([]byte) error {
	return func(body []byte) error {
		cmd := string(body)
		fce, ok := callback[cmd]
		if !ok {
			slog.Warn("unknown mqtt command",
				slog.String("cmd", cmd),
				slog.String("type", entityType),
			)
			return fmt.Errorf("unknown mqtt command: %s", cmd)
		}
		if fce == nil {
			slog.Warn("mqtt command not bound",
				slog.String("cmd", cmd),
				slog.String("type", entityType),
			)
			return fmt.Errorf("mqtt command not bound: %s", cmd)
		}
		return fce()
	}
}
