package executor

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
)

type Option func(*Service)

func WithRawStatePrefix(prefix string) Option {
	return func(s *Service) {
		s.rawStatePrefix = prefix
	}
}

func New(ctx context.Context, origin Origin, nc *nats.Conn, opts ...Option) *Service {
	s := &Service{
		ctx:     ctx,
		nc:      nc,
		origin:  origin,
		devices: map[string]*EntityRegistry{},
		updates: make(chan struct{}, 1),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

type Service struct {
	ctx context.Context
	nc  *nats.Conn

	origin Origin

	rawStatePrefix string

	mutex sync.Mutex

	devices map[string]*EntityRegistry

	updates chan struct{}
}

// Start returns only after the command callbacks still running at ctx end
// have finished, so callers can tear down what those callbacks use.
func (s *Service) Start() {
	defer s.waitCommands()

	if err := RegisterBridgeMapping(s.nc, s.origin.Name); err != nil {
		slog.Error("registering bridge mapping", slog.String("origin", s.origin.Name), slog.Any("err", err))
	}

	retry := make(chan struct{}, 1)

	doRetry := func() {
		select {
		case retry <- struct{}{}:
		default:
		}
	}

	publishStates := func() {
		if err := s.PublishStates(); err != nil {
			slog.Error("publishing states", slog.Any("err", err))
			doRetry()
		}
	}

	publishDiscovery := func() {
		for i := range 10 {
			if err := s.PublishDiscovery(); err != nil {
				slog.Error("publishing discovery", slog.Any("err", err), slog.Int("attempt", i+1))
				if !microSleep(s.ctx) {
					return
				}
				continue
			}

			break
		}

		// give HA time to subscribe on the topics
		if !sleep(s.ctx, 5*time.Second) {
			return
		}

		publishStates()
	}

	sub, err := s.nc.Subscribe("homeassistant.status", func(msg *nats.Msg) {
		status := string(msg.Data)
		if status != "online" || s.ctx.Err() != nil {
			return
		}

		// Run in a separate goroutine to avoid blocking the NATS message handler.
		go publishDiscovery()
	})
	if err != nil {
		slog.Error("subscribing to homeassistant.status", slog.Any("err", err))
	}
	defer sub.Unsubscribe()

	publishDiscovery()

	for {
		select {
		case <-s.ctx.Done():
			return

		case <-time.After(5 * time.Minute):
			publishStates()

		case <-retry:
			if microSleep(s.ctx) {
				publishStates()
			}

		case <-s.updates:
			publishDiscovery()
		}
	}
}

func (s *Service) waitCommands() {
	s.mutex.Lock()
	devices := make([]*EntityRegistry, 0, len(s.devices))
	for _, dev := range s.devices {
		devices = append(devices, dev)
	}
	s.mutex.Unlock()

	for _, dev := range devices {
		dev.waitCommands()
	}
}

func (s *Service) PublishDiscovery() error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	var errs error
	for _, dev := range s.devices {
		err := dev.PublishDiscovery()
		errs = errors.Join(errs, err)
	}

	return errs
}

func (s *Service) PublishStates() error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	var errs error
	for _, dev := range s.devices {
		errs = errors.Join(errs, dev.PublishStates())
	}

	return errs
}

func microSleep(ctx context.Context) bool {
	return sleep(ctx, (400+time.Duration(rand.IntN(300)))*time.Millisecond)
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
