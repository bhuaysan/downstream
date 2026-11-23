package engine

import (
	"context"
	"testing"
	"time"

	"downstream/internal/store"
)

// returnsWithin runs fn in a goroutine and fails the test unless it
// returns within d. A deadlocked fn leaks its goroutine but cannot hang
// the test binary.
func returnsWithin(t *testing.T, what string, d time.Duration, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not return within %v (deadlock?)", what, d)
	}
}

// recheck.go: a recheck that resets nothing, for a job whose JobDone was
// reported while it was held, finishes the job (unhold: "the scheduler
// reported JobDone during the hold (see finishHeld)"). recheck holds
// e.ckMu; finishing must not take it again, or the engine and its
// shutdown hang.
func TestRecheckThatResetsNothingFinishesJob(t *testing.T) {
	// The flusher must not recheck the job on its own while the test sets
	// it up: no tick during the test, and markRecheck's wake-up is not
	// sent (the job is flagged and held directly).
	e, st := unitEngineWith(t, time.Hour)
	events, unsubscribe := e.Subscribe()
	defer unsubscribe()

	jv, err := e.AddNZB(t.Context(), AddRequest{Name: "recheck", Data: []byte(twoFileNZB)})
	if err != nil {
		t.Fatalf("AddNZB: %v", err)
	}
	e.sched.setServers([]schedServer{{ID: "fake", Priority: 0}})
	ta := mustNext(t, e.sched, "fake")
	tb := mustNext(t, e.sched, "fake")
	ra := e.sched.complete(ta)
	rb := e.sched.complete(tb)
	if !rb.JobDone {
		t.Fatalf("scheduler results %+v and %+v, want JobDone on the second", ra, rb)
	}

	// Flag and hold the job as markRecheck does (a checkpoint found an
	// open file replaced by a same-size copy, for example).
	e.mu.Lock()
	j := e.jobs[jv.ID]
	if j == nil {
		e.mu.Unlock()
		t.Fatalf("job %s not in the engine", jv.ID)
	}
	j.rechecking = true
	e.hold(j)
	e.mu.Unlock()

	// The workers book their results during the hold; JobDone is
	// reported and deferred to the last unhold.
	d := &delivery{server: "fake", bytes: 1000}
	returnsWithin(t, "settle during the hold", 5*time.Second, func() {
		e.settle(t.Context(), ta, ra, d)
		e.settle(t.Context(), tb, rb, d)
	})
	e.mu.Lock()
	reported, holds := j.doneReported, j.holds
	e.mu.Unlock()
	if !reported || holds != 1 {
		t.Fatalf("after booking during the hold: doneReported %v, holds %d; want true and 1", reported, holds)
	}

	// No file has data on disk, so the recheck resets nothing.
	returnsWithin(t, "recheck", 5*time.Second, func() { e.recheck(t.Context(), j) })
	returnsWithin(t, "checkpoint after the recheck", 5*time.Second, func() {
		if err := e.checkpoint(t.Context()); err != nil {
			t.Errorf("checkpoint: %v", err)
		}
	})

	rec, err := st.Job(t.Context(), jv.ID)
	if err != nil {
		t.Fatalf("store.Job: %v", err)
	}
	if rec.State != store.StateCompleted {
		t.Fatalf("job state after the recheck = %s, want %s", rec.State, store.StateCompleted)
	}
	removed := false
	timeout := time.After(5 * time.Second)
	for !removed {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("event subscription closed")
			}
			if r, isRemoved := ev.Data.(JobRemoved); isRemoved && r.ID == jv.ID {
				removed = true
			}
		case <-timeout:
			t.Fatal("no job.removed for the rechecked job within 5 s")
		}
	}

	// Shutdown takes the checkpoint mutex once more.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	returnsWithin(t, "a second checkpoint", 5*time.Second, func() {
		if err := e.checkpoint(ctx); err != nil {
			t.Errorf("checkpoint: %v", err)
		}
	})
}
