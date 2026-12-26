package notify

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAReplayedDownDoesNotReopenAPausedMonitorsOutage(t *testing.T) {
	h := newHarness(t, Options{})
	good := h.addChannel(t, "good")
	bad := h.addChannel(t, "bad")
	bad.FailWith(errors.New("provider down"))
	h.assign(7, assignSpec{id: 1, typ: "good"}, assignSpec{id: 2, typ: "bad"})
	h.store.SetMonitorSettings(7, MonitorSettings{Name: "API", ResendInterval: 3 * time.Minute})

	down := downEvent(7, "API")
	down.At = h.clk.Now()
	h.d.HandleStateChange(down)
	h.drain(t)

	h.clk.Advance(time.Minute)
	h.d.Reset(7) // what a pause calls
	h.expireOutboxLeases()
	h.d.sweepOutbox(context.Background())
	h.drain(t)
	h.clk.Advance(10 * time.Minute)
	h.drain(t)
	if good.Count() != 1 {
		t.Fatalf("a paused monitor sent %d messages, want only the DOWN from before the pause", good.Count())
	}

	// It alerts normally once it is back.
	again := downEvent(7, "API")
	again.At = h.clk.Now()
	h.d.HandleStateChange(again)
	h.drain(t)
	if good.Count() != 2 {
		t.Fatalf("the first outage after resuming was not announced (messages %d)", good.Count())
	}
}
