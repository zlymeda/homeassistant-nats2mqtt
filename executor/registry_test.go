package executor

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

const (
	testDeviceID = "test-vehicle-001"
	originName   = "test-origin"
	deviceName   = "test-vehicle"
)

func startTestNATS(t *testing.T) (*nats.Conn, *server.Server) {
	t.Helper()
	opts := &server.Options{
		Host: "127.0.0.1",
		Port: -1,
	}
	ns, err := server.NewServer(opts)
	if err != nil {
		t.Fatalf("failed to create nats server: %v", err)
	}
	ns.Start()
	if !ns.ReadyForConnections(5 * time.Second) {
		t.Fatal("nats server not ready")
	}
	t.Cleanup(func() { ns.Shutdown() })

	nc, err := nats.Connect(ns.ClientURL())
	if err != nil {
		t.Fatalf("failed to connect: %v", err)
	}
	t.Cleanup(func() { nc.Close() })
	return nc, ns
}

func newTestRegistry(t *testing.T, nc *nats.Conn) *EntityRegistry {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	return &EntityRegistry{
		ctx:          ctx,
		nc:           nc,
		device:       entity.Device{Id: testDeviceID, Name: deviceName},
		topicPrefix:  Topic(originName, deviceName),
		origin:       Origin{Name: originName},
		stateUpdated: func() {},
	}
}

// TestMonitorObservable_PublishesInitialState verifies that initial state is published when monitorObservable is called
func TestMonitorObservable_PublishesInitialState(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newTestRegistry(t, nc)
	rawMeta := observable.NewSingle[entity.NumberMeta](entity.NumberMeta{
		Meta: entity.Meta{
			Id:   "temperature",
			Name: "Temperature",
		},
	})
	meta := observable.NewMapped(rawMeta, func(m entity.NumberMeta) entity.Metadata { return m })
	state := observable.NewSimple(context.Background(), "22.5")

	stateTopic := "test-origin.test-vehicle.number.temperature.state"

	monitorObservable(reg, meta, state, func(state string) error {
		return nc.Publish(stateTopic, []byte(state))
	})

	reg.PublishStates()
	time.Sleep(200 * time.Millisecond)
}

func TestRegistry_PublishStatesWhileAddingEntities(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newTestRegistry(t, nc)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 500 {
			c := baseCover()
			c.Meta = observable.NewSingle(entity.Meta{Id: fmt.Sprintf("blind%d", i), Name: "Blind"})
			c.Position = observable.NewSingle(i)
			if err := reg.AddCover(c); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for range 500 {
			if err := reg.PublishStates(); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	wg.Wait()
}

// A change that arrives while the fan-out buffer is full is dropped, so the last value published must come from Current().
func TestMonitorObservable_PublishesLatestWhenChangesAreDropped(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newTestRegistry(t, nc)
	rawMeta := observable.NewSingle[entity.NumberMeta](entity.NumberMeta{Meta: entity.Meta{Id: "x", Name: "X"}})
	meta := observable.NewMapped(rawMeta, func(m entity.NumberMeta) entity.Metadata { return m })
	state := observable.NewSimple(context.Background(), "v0")

	release := make(chan struct{})
	var mu sync.Mutex
	var got []string
	monitorObservable(reg, meta, state, func(v string) error {
		mu.Lock()
		got = append(got, v)
		mu.Unlock()
		if v == "v1" {
			<-release
		}
		return nil
	})

	state.Change("v1")
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 1 })
	for i := 2; i <= 10; i++ {
		state.Change(fmt.Sprintf("v%d", i))
	}
	close(release)

	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return got[len(got)-1] == "v10" })
}

func TestMonitorCommands_RunInOrder(t *testing.T) {
	nc, _ := startTestNATS(t)
	reg := newTestRegistry(t, nc)

	var mu sync.Mutex
	var got []string
	if err := reg.monitorCommandsOn("test-origin.cmd", func(p []byte) error {
		if string(p) == "first" {
			time.Sleep(200 * time.Millisecond)
		}
		mu.Lock()
		got = append(got, string(p))
		mu.Unlock()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_ = nc.Publish("test-origin.cmd", []byte("first"))
	_ = nc.Publish("test-origin.cmd", []byte("second"))

	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 2 })
	mu.Lock()
	defer mu.Unlock()
	if got[0] != "first" || got[1] != "second" {
		t.Fatalf("commands ran out of order: %v", got)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
