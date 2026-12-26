package engine_test

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Ariazonaa/statwarden/internal/anomaly"
	"github.com/Ariazonaa/statwarden/internal/domain"
	"github.com/Ariazonaa/statwarden/internal/monitor/engine"
	"github.com/Ariazonaa/statwarden/internal/monitor/registry"
)

// Edits, pauses and type changes that meet a check or a state the previous
// configuration left behind. The fakes and helpers live in engine_test.go.

// An edit that lands while a check is writing its result supersedes the check,
// but not what the check has already stored and announced. The DOWN was in the
// database and with the dispatcher while the engine went on believing UP, so
// the next success was no transition: the row stayed "down" and the outage was
// never resolved.
func TestAnEditDuringPersistDoesNotLoseTheWrittenTransition(t *testing.T) {
	reg := registry.New()
	reg.Register(&scriptChecker{typ: "fake", queue: []domain.CheckResult{down()}, fallback: up()})

	inPersist := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	store := &hookStore{MemStore: engine.NewMemStore()}
	store.onHeartbeat = func() {
		once.Do(func() {
			close(inPersist)
			<-release
		})
	}
	rec := &eventRecorder{}
	e, _, clk := newEngine(t, engine.Options{Registry: reg, Store: store, OnEvent: rec.record})
	m := testMonitor(1, "fake")
	if err := e.Upsert(m); err != nil {
		t.Fatal(err)
	}
	if err := e.CheckNow(1); err != nil {
		t.Fatal(err)
	}
	<-inPersist
	m.Config = json.RawMessage(`{"host":"new.example.test"}`)
	if err := e.Upsert(m); err != nil {
		t.Fatal(err)
	}
	close(release)
	waitFor(t, "the re-armed timer", func() bool { return clk.Armed() == 1 })
	if got := kinds(rec.all()); got != "D" {
		t.Fatalf("events = %q, want the DOWN; this test cannot prove anything", got)
	}

	runChecks(t, clk, store.MemStore, 1, 1, 0) // up
	waitFor(t, "the check to finish", func() bool { return clk.Armed() == 1 })
	if got := kinds(rec.all()); got != "D U" {
		t.Errorf("events = %q, want %q: the announced outage was never resolved", got, "D U")
	}
	if st, _ := store.Status(1); st != domain.StatusUp {
		t.Errorf("stored status = %s, want up", st)
	}
}

// A push monitor's status lives in its row; the engine's own copy is frozen at
// job creation. Turned into a checked type, the monitor started from that
// frozen copy: DOWN in the row and "up" in memory meant the first success was
// no transition, so the row said "down" for good and nothing resolved the
// outage.
func TestAPushMonitorTurnedActiveStartsFromItsRealStatus(t *testing.T) {
	reg := registry.New()
	reg.Register(&passiveChecker{scriptChecker{typ: "pushy", fallback: up()}})
	reg.Register(&scriptChecker{typ: "fake", fallback: up()})
	rec := &eventRecorder{}
	e, store, clk := newEngine(t, engine.Options{Registry: reg, OnEvent: rec.record})

	m := testMonitor(1, "pushy") // up when its job is created
	if err := e.Upsert(m); err != nil {
		t.Fatal(err)
	}
	e.SetPassiveStatus(1, domain.StatusDown) // the watchdog trips it
	m.Type, m.Status = "fake", domain.StatusDown
	if err := e.Upsert(m); err != nil {
		t.Fatal(err)
	}
	firstCheck(t, clk, store)
	if got := kinds(rec.all()); got != "U" {
		t.Errorf("events = %q, want the recovery", got)
	}
	if st, _ := store.Status(1); st != domain.StatusUp {
		t.Errorf("stored status = %q, want up", st)
	}
}

// A paused parent is not a parent that is down. For a checked parent Pause
// already said so; for a push parent the engine kept the DOWN it was paused in,
// and with no beats to ever change that, every child's alert was held back as
// "parent-down" until someone resumed the parent.
func TestAPausedPushParentStopsSuppressingItsChildren(t *testing.T) {
	reg := registry.New()
	reg.Register(&passiveChecker{scriptChecker{typ: "pushy", fallback: up()}})
	reg.Register(&scriptChecker{typ: "fake", fallback: down()})
	rec := &eventRecorder{}
	e, store, clk := newEngine(t, engine.Options{Registry: reg, OnEvent: rec.record})

	parent := testMonitor(1, "pushy")
	parent.Status = domain.StatusDown
	if err := e.Upsert(parent); err != nil {
		t.Fatal(err)
	}
	if err := e.Pause(1); err != nil {
		t.Fatal(err)
	}
	child := testMonitor(2, "fake")
	child.ParentID = &parent.ID
	if err := e.Upsert(child); err != nil {
		t.Fatal(err)
	}
	firstCheck(t, clk, store)
	if got := kinds(rec.all()); got != "D" {
		t.Fatalf("events = %q, want an unsuppressed DOWN of the child", got)
	}
}

// Activating a paused monitor through an edit is a resume by another name. It
// kept the failure count of the outage it was paused in, so the first failed
// check went straight to DOWN without any of the configured retries.
func TestReactivatingByEditStartsWithFreshRetries(t *testing.T) {
	reg := registry.New()
	reg.Register(&scriptChecker{typ: "fake", fallback: down()})
	rec := &eventRecorder{}
	e, store, clk := newEngine(t, engine.Options{Registry: reg, OnEvent: rec.record})

	m := testMonitor(1, "fake")
	m.MaxRetries = 2
	if err := e.Upsert(m); err != nil {
		t.Fatal(err)
	}
	firstCheck(t, clk, store)
	n := runChecks(t, clk, store, 1, 2, time.Minute) // third failure: DOWN
	if got := kinds(rec.all()); got != "P D" {
		t.Fatalf("events = %q, want %q", got, "P D")
	}
	if err := e.Pause(1); err != nil {
		t.Fatal(err)
	}
	if err := e.Upsert(m); err != nil {
		t.Fatal(err)
	}
	runChecks(t, clk, store, n, 1, 0)
	if st, _ := e.StatusOf(1); st != domain.StatusPending {
		t.Fatalf("status after the first failure = %s, want pending (2 retries configured)", st)
	}
}

// A monitor can be PENDING at the moment its flapping window runs out. Settling
// right then found it "not up", so the recovery it owed was dropped, and the
// PENDING→UP that followed is not one the dispatcher alerts on: the channels
// told DOWN never heard "back online".
func TestFlappingThatEndsWhilePendingStillResolvesTheOutage(t *testing.T) {
	reg := registry.New()
	// D, U, D (announced), U (trips: held), then quiet, and one blip exactly
	// when the window has passed.
	chk := &scriptChecker{typ: "fake", queue: []domain.CheckResult{
		down(), down(), up(), down(), down(), up(),
		up(), up(), up(), up(), up(), up(), up(), up(), up(),
		down(),
	}, fallback: up()}
	reg.Register(chk)
	rec := &eventRecorder{}
	e, store, clk := newEngine(t, engine.Options{
		Registry: reg, OnEvent: rec.record, FlapThreshold: 4, FlapWindow: 10 * time.Minute,
	})
	m := testMonitor(1, "fake")
	m.MaxRetries = 1
	if err := e.Upsert(m); err != nil {
		t.Fatal(err)
	}
	firstCheck(t, clk, store)
	n := runChecks(t, clk, store, 1, 5, time.Minute)
	if got, want := kinds(rec.all()), "P D U P D F+ U~"; got != want {
		t.Fatalf("events while flapping = %q, want %q", got, want)
	}
	runChecks(t, clk, store, n, 11, time.Minute)
	resolved := false
	for _, ev := range rec.all()[7:] {
		if ev.From == domain.StatusDown && ev.To == domain.StatusUp && !ev.Suppressed {
			resolved = true
		}
	}
	if !resolved {
		t.Fatalf("events = %q: the announced outage was never resolved", kinds(rec.all()))
	}
}

// The latency baseline describes one target. Kept across an edit, a move from a
// 5 ms target to a healthy 200 ms one read as a sustained slow-down — and since
// the baseline is frozen during an anomaly, one that could never clear.
func TestANewTargetGetsANewLatencyBaseline(t *testing.T) {
	reg := registry.New()
	lat := func(ms int) domain.CheckResult {
		return domain.CheckResult{Status: domain.StatusUp, Latency: time.Duration(ms) * time.Millisecond}
	}
	chk := &scriptChecker{typ: "fake", queue: []domain.CheckResult{lat(5), lat(6), lat(5), lat(6)}, fallback: lat(200)}
	reg.Register(chk)
	rec := &eventRecorder{}
	e, store, clk := newEngine(t, engine.Options{
		Registry: reg, OnEvent: rec.record,
		Anomaly: anomaly.New(anomaly.Config{MinSamples: 3, Consecutive: 2}),
	})
	m := testMonitor(1, "fake")
	if err := e.Upsert(m); err != nil {
		t.Fatal(err)
	}
	firstCheck(t, clk, store)
	n := runChecks(t, clk, store, 1, 3, time.Minute)
	m.Config = json.RawMessage(`{"host":"new.example.test"}`)
	if err := e.Upsert(m); err != nil {
		t.Fatal(err)
	}
	n = runChecks(t, clk, store, n, 1, 0)
	runChecks(t, clk, store, n, 5, time.Minute)
	for _, ev := range rec.all() {
		if ev.Anomaly != nil {
			t.Fatalf("anomaly raised against the previous target's baseline: %s", ev.Message)
		}
	}
}
