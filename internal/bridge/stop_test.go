package bridge

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jh85/shgterm/internal/csa"
)

func TestStopControllerNilSafe(t *testing.T) {
	var sc *StopController
	if sc.Requested() {
		t.Fatal("nil StopController must report Requested=false")
	}
	if sc.Toggle() {
		t.Fatal("nil StopController.Toggle must return false")
	}
	sc.Set(true) // must not panic
	if sc.Notify() != nil {
		t.Fatal("nil StopController.Notify must return nil channel")
	}
}

func TestStopControllerToggleAndNotify(t *testing.T) {
	sc := NewStopController()
	if sc.Requested() {
		t.Fatal("new StopController must start false")
	}
	if !sc.Toggle() || !sc.Requested() {
		t.Fatal("first Toggle must set Requested=true")
	}
	select {
	case <-sc.Notify():
	default:
		t.Fatal("Notify channel must be signaled when toggled on")
	}

	if sc.Toggle() || sc.Requested() {
		t.Fatal("second Toggle must cancel back to Requested=false")
	}
	select {
	case <-sc.Notify():
		t.Fatal("Notify channel should not be signaled when toggling off")
	default:
	}

	// Repeated Set(true) must not block even if Notify buffer is full.
	sc.Set(true)
	sc.Set(true)
	if !sc.Requested() {
		t.Fatal("Set(true) must keep Requested=true")
	}
}

func TestWaitForGameSummaryStopsWhenRequested(t *testing.T) {
	client := csa.New(csa.Options{Host: "127.0.0.1", Port: 4081})
	sc := NewStopController()

	// Pre-trigger toggle on then off to leave a stale token in Notify;
	// waitForGameSummary must ignore it and keep waiting until actually toggled on.
	sc.Toggle()
	sc.Toggle()

	done := make(chan error, 1)
	go func() {
		_, err := waitForGameSummary(context.Background(), client, sc)
		done <- err
	}()

	select {
	case err := <-done:
		t.Fatalf("waitForGameSummary returned early on cancelled stop: %v", err)
	case <-time.After(30 * time.Millisecond):
	}

	// Now toggle on — waitForGameSummary must wake up immediately.
	sc.Toggle()
	select {
	case err := <-done:
		if !errors.Is(err, errStopAfterGame) {
			t.Fatalf("expected errStopAfterGame, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("waitForGameSummary did not wake up after StopController.Toggle()")
	}
}
