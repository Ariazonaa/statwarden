package notify

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Ariazonaa/statwarden/internal/domain"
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

func TestAReplayedEscalationDoesNotEscalateALaterOutage(t *testing.T) {
	h := newHarness(t, Options{})
	h.addChannel(t, "first")
	oncall := h.addChannel(t, "oncall")
	oncall.FailWith(errors.New("provider down"))
	h.assign(7, assignSpec{id: 1, typ: "first"}, assignSpec{id: 2, typ: "oncall", escalation: 30 * time.Minute})

	send := func(ev domain.StateChange) {
		ev.At = h.clk.Now()
		h.d.HandleStateChange(ev)
		h.drain(t)
	}
	send(downEvent(7, "API"))
	h.clk.Advance(30 * time.Minute) // escalation fires and fails
	h.drain(t)
	h.clk.Advance(time.Minute)
	send(upEvent(7, "API"))
	oncall.FailWith(nil)
	h.clk.Advance(time.Minute)
	send(downEvent(7, "API"))

	h.expireOutboxLeases()
	h.d.sweepOutbox(context.Background())
	h.drain(t)
	if oncall.Count() != 0 {
		t.Fatal("the on-call channel was paged at the start of a new outage")
	}
	h.clk.Advance(30 * time.Minute)
	h.drain(t)
	if oncall.Count() != 1 {
		t.Fatalf("the new outage's own escalation was sent %d times, want 1", oncall.Count())
	}
}

func TestARetriedEventKeepsItsTimestamp(t *testing.T) {
	for _, tc := range []struct {
		name string
		fire func(h *harness)
	}{
		{"escalation", func(h *harness) {
			ev := downEvent(7, "API")
			ev.At = h.clk.Now()
			h.d.HandleStateChange(ev)
			h.drain(t)
			h.clk.Advance(10 * time.Minute)
		}},
		{"certificate", func(h *harness) {
			h.d.HandleCertExpiry(CertExpiryEvent{MonitorID: 7, MonitorName: "API", DaysRemaining: 7})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, Options{})
			rec := &recordingNotifier{}
			h.reg.Register(rec)
			h.assign(7, assignSpec{id: 1, typ: "recording", escalation: 10 * time.Minute})
			tc.fire(h)
			h.drain(t)
			h.clk.Advance(6 * time.Minute)
			h.expireOutboxLeases()
			h.d.sweepOutbox(context.Background())
			h.drain(t)
			if len(rec.at) != 2 {
				t.Fatalf("sends = %d, want the first try and one retry", len(rec.at))
			}
			if !rec.at[0].Equal(rec.at[1]) {
				t.Errorf("the retry carries %s, the first try carried %s", rec.at[1], rec.at[0])
			}
		})
	}
}

// recordingNotifier always fails and records the timestamp of every attempt.
type recordingNotifier struct {
	mu sync.Mutex
	at []time.Time
}

func (*recordingNotifier) Type() string                   { return "recording" }
func (*recordingNotifier) Validate(json.RawMessage) error { return nil }
func (n *recordingNotifier) Send(_ context.Context, _ json.RawMessage, ev domain.NotificationEvent) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.at = append(n.at, ev.At)
	return errors.New("provider down")
}
