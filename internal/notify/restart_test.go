package notify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ariazonaa/statwarden/internal/domain"
	"github.com/Ariazonaa/statwarden/internal/testutil"
)

// delivery log survive, everything in memory is gone.
func (h *harness) restart(t *testing.T, opts Options) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testutil.Wait(2*time.Second))
	defer cancel()
	if err := h.d.Stop(ctx); err != nil {
		t.Fatalf("stop the first process: %v", err)
	}
	opts.Store, opts.Clock, opts.Registry = h.store, h.clk, h.reg
	d := New(opts)
	d.Start()
	h.d = d
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), testutil.Wait(2*time.Second))
		defer cancel()
		_ = d.Stop(ctx)
	})
}

func TestAReplayedDownAfterARestartDoesNotReopenAFinishedOutage(t *testing.T) {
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
	up := upEvent(7, "API")
	up.At = h.clk.Now()
	h.d.HandleStateChange(up)
	h.drain(t)
	if good.Count() != 2 {
		t.Fatalf("good channel got %d messages for down+up, want 2", good.Count())
	}

	h.clk.Advance(time.Minute)
	h.restart(t, Options{})
	if err := h.d.Restore(context.Background()); err != nil { // nothing is down
		t.Fatal(err)
	}
	h.expireOutboxLeases()
	h.d.sweepOutbox(context.Background())
	h.drain(t)
	h.clk.Advance(10 * time.Minute)
	h.drain(t)

	if good.Count() != 2 {
		t.Fatalf("good channel got %d messages, want still 2: the restart reopened an "+
			"outage that was over (last: %q)", good.Count(), good.Sent()[good.Count()-1].Status)
	}
	if pending := h.store.PendingOutbox(); len(pending) != 0 {
		t.Fatalf("outbox still holds %+v", pending)
	}
}

func TestAReplayedDownAfterARestartStillAlertsForAnOpenOutage(t *testing.T) {
	h := newHarness(t, Options{})
	ch := h.addChannel(t, "c")
	ch.FailWith(errors.New("provider down"))
	h.assign(7, assignSpec{id: 1, typ: "c"})

	down := downEvent(7, "API")
	down.At = h.clk.Now()
	h.d.HandleStateChange(down)
	h.drain(t)
	ch.FailWith(nil)

	h.clk.Advance(time.Minute)
	h.restart(t, Options{})
	h.store.SetOpenOutages(Outage{MonitorID: 7, Since: down.At})
	if err := h.d.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.expireOutboxLeases()
	h.d.sweepOutbox(context.Background())
	h.drain(t)
	if ch.Count() != 1 || ch.Sent()[0].Status != domain.StatusDown {
		t.Fatalf("deliveries = %d, want the one DOWN the last process could not send", ch.Count())
	}
}

func TestAFailedRecoveryIsStillDeliveredAfterARestart(t *testing.T) {
	h := newHarness(t, Options{})
	heard := h.addChannel(t, "heard")
	owed := h.addChannel(t, "owed")
	never := h.addChannel(t, "never")
	never.FailWith(errors.New("provider down"))
	h.assign(7, assignSpec{id: 1, typ: "heard"}, assignSpec{id: 2, typ: "owed"}, assignSpec{id: 3, typ: "never"})

	down := downEvent(7, "API")
	down.At = h.clk.Now()
	h.d.HandleStateChange(down)
	h.drain(t)
	never.FailWith(nil)
	owed.FailWith(errors.New("provider down"))
	h.clk.Advance(time.Minute)
	up := upEvent(7, "API")
	up.At = h.clk.Now()
	h.d.HandleStateChange(up)
	h.drain(t)
	owed.FailWith(nil)

	h.clk.Advance(time.Minute)
	h.restart(t, Options{})
	if err := h.d.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.expireOutboxLeases()
	h.d.sweepOutbox(context.Background())
	h.drain(t)

	if owed.Count() != 2 || owed.Sent()[owed.Count()-1].Status != domain.StatusUp {
		t.Fatalf("the channel that was told DOWN got %d messages, want the recovery too", owed.Count())
	}
	if heard.Count() != 2 {
		t.Errorf("the channel that already had the recovery got %d messages, want 2", heard.Count())
	}
	if never.Count() != 0 {
		t.Errorf("a channel that never heard of the outage was told it ended")
	}
}
