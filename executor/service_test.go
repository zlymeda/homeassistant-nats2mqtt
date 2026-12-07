package executor

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/zlymeda/homeassistant-nats2mqtt/entity"
	"github.com/zlymeda/homeassistant-nats2mqtt/observable"
)

func startService(t *testing.T, nc *nats.Conn) (*nats.Subscription, context.CancelFunc, <-chan struct{}) {
	t.Helper()
	sub, err := nc.SubscribeSync(Topic("homeassistant", "device", originName, testDeviceID, "config"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sub.Unsubscribe() })

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	svc := New(ctx, Origin{Name: originName}, nc)
	svc.AddDevice(testDevice())

	done := make(chan struct{})
	go func() {
		svc.Start()
		close(done)
	}()

	if _, err := sub.NextMsg(2 * time.Second); err != nil {
		t.Fatalf("no initial discovery: %v", err)
	}
	return sub, cancel, done
}

func TestService_StopsListeningForHAStatus(t *testing.T) {
	nc, _ := startTestNATS(t)
	sub, cancel, done := startService(t, nc)

	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Start did not return")
	}
	for {
		if _, err := sub.NextMsg(100 * time.Millisecond); err != nil {
			break
		}
	}

	if err := nc.Publish("homeassistant.status", []byte("online")); err != nil {
		t.Fatal(err)
	}
	if msg, err := sub.NextMsg(time.Second); err == nil {
		t.Fatalf("discovery published after stop: %s", msg.Data)
	}
}

func TestService_StartReturnsPromptlyOnCancel(t *testing.T) {
	nc, _ := startTestNATS(t)
	_, cancel, done := startService(t, nc)

	start := time.Now()
	cancel()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Start did not return within 500ms of cancel")
	}
	t.Logf("returned after %v", time.Since(start))
}

func TestService_StartWaitsForInFlightCommandsAndDropsLateOnes(t *testing.T) {
	nc, _ := startTestNATS(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	svc := New(ctx, Origin{Name: originName}, nc)
	reg := svc.AddDevice(testDevice())

	started := make(chan struct{}, 4)
	release := make(chan struct{})
	var presses atomic.Int32
	if err := reg.AddButton(&entity.Button{
		Meta: observable.NewSingle(entity.Meta{Id: "slow", Name: "Slow"}),
		Press: func() error {
			presses.Add(1)
			started <- struct{}{}
			<-release
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		svc.Start()
		close(done)
	}()

	subject := Topic(originName, testDeviceID, "button", "slow", "cmd")
	if err := nc.Publish(subject, []byte("PRESS")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("command not started")
	}

	cancel()
	if err := nc.Publish(subject, []byte("PRESS")); err != nil {
		t.Fatal(err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
		t.Fatal("Start returned while a command was in flight")
	case <-time.After(300 * time.Millisecond):
	}

	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Start did not return after the command finished")
	}
	time.Sleep(100 * time.Millisecond)
	if n := presses.Load(); n != 1 {
		t.Fatalf("presses = %d, want 1 (command after cancel must be dropped)", n)
	}
}
