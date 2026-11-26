package search

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

// Tests of the Service lifecycle (docs/search.md "Fan-out" first paragraph,
// step 4 "service shutdown"; decisions file "Lifecycle").

// svcCalls runs every method that needs a running service and returns the
// errors by name.
func svcCalls(ctx context.Context, svc *Service) map[string]error {
	out := map[string]error{}
	_, out["Search"] = svc.Search(ctx, "dune", SortRelevance)
	_, out["Snapshot"] = svc.Snapshot(ctx, "some-run")
	_, out["Retry"] = svc.Retry(ctx, "some-run", "some-indexer")
	_, out["Grab"] = svc.Grab(ctx, "some-result")
	_, out["RefreshCaps"] = svc.RefreshCaps(ctx, "some-indexer")
	return out
}

// Calls before Run get ErrNotRunning; Subscribe works before Run and its
// subscriber gets the snapshots of a search made after Run started.
func TestServiceNotRunningBeforeRun(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	r.addIndexer("Alpha", f)

	ch, cancel := r.svc.Subscribe()
	defer cancel()
	select {
	case s, ok := <-ch:
		t.Fatalf("Subscribe before Run: channel delivered (%v, ok=%v), want it open and empty", s.ID, ok)
	default:
	}
	for name, err := range svcCalls(r.ctx(), r.svc) {
		if !errors.Is(err, ErrNotRunning) {
			t.Errorf("%s before Run: error = %v, want ErrNotRunning", name, err)
		}
	}

	r.start()
	snap := r.mustSearch("dune", SortRelevance)
	timeout := time.After(svcWait)
	for {
		select {
		case s, ok := <-ch:
			if !ok {
				t.Fatal("the subscription made before Run was closed")
			}
			if s.ID == snap.ID && s.Revision == 1 {
				return
			}
		case <-timeout:
			t.Fatal("the subscription made before Run got no snapshot of the run")
		}
	}
}

// decisions "Lifecycle": after Run returned, every method gets
// ErrNotRunning and Subscribe gives a closed channel.
func TestServiceNotRunningAfterRun(t *testing.T) {
	r := newSvcRig(t, 0)
	r.addIndexer("Alpha", newSvcNewznab(t, svcDuneItems("a")...))
	w := r.watch()
	r.start()
	r.mustSearch("dune", SortRelevance)

	if msg := r.halt(); msg != "" {
		t.Fatal(msg)
	}
	w.waitClosed()
	for name, err := range svcCalls(r.ctx(), r.svc) {
		if !errors.Is(err, ErrNotRunning) {
			t.Errorf("%s after Run: error = %v, want ErrNotRunning", name, err)
		}
	}
	ch, cancel := r.svc.Subscribe()
	defer cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Error("Subscribe after Run delivered a snapshot, want a closed channel")
		}
	case <-time.After(svcWait):
		t.Error("Subscribe after Run returned an open channel, want a closed one")
	}
}

// docs/search.md step 4: when the service context ends, Run cancels the
// indexer requests, waits for them and returns nil; the outcome is dropped:
// no snapshot, no store status change.
func TestServiceShutdownDropsInFlightOutcome(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	entered := make(chan struct{}, 1)
	cancelled := make(chan struct{})
	f.setSearch(func(_ http.ResponseWriter, req *http.Request) {
		entered <- struct{}{}
		select {
		case <-req.Context().Done():
			close(cancelled)
		case <-f.stop:
		}
	})
	r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	snap := r.mustSearch("dune", SortRelevance)
	select {
	case <-entered:
	case <-time.After(svcWait):
		t.Fatal("the indexer was not asked")
	}

	r.cancel()
	select {
	case <-r.exited:
	case <-time.After(svcStopWait):
		t.Fatalf("Run did not return within %v after its context was cancelled", svcStopWait)
	}
	if r.runErr != nil {
		t.Errorf("Run returned %v, want nil", r.runErr)
	}
	select {
	case <-cancelled:
	case <-time.After(svcWait):
		t.Error("the in-flight request was not cancelled")
	}
	w.waitClosed()

	got := w.of(snap.ID)
	if len(got) != 1 || got[0].Revision != 1 || !got[0].Running {
		t.Errorf("published snapshots of the run = %+v, want only revision 1 (the dropped outcome is not published)", got)
	}
	if n := r.st.statusCallCount(); n != 0 {
		t.Errorf("SetIndexerStatus called %d times, want 0 (shutdown is not reported)", n)
	}
	for name, err := range svcCalls(r.ctx(), r.svc) {
		if !errors.Is(err, ErrNotRunning) {
			t.Errorf("%s after shutdown: error = %v, want ErrNotRunning", name, err)
		}
	}
}

// Run returns without a search in flight too, and a search that is running
// when the service stops does not keep Run waiting: every goroutine the
// service owns ends (the in-flight handler is released by the context only).
func TestServiceShutdownWithSeveralSearches(t *testing.T) {
	r := newSvcRig(t, 0)
	f := newSvcNewznab(t, svcDuneItems("a")...)
	entered := make(chan struct{}, 8)
	f.setSearch(f.hang(entered))
	r.addIndexer("Alpha", f)
	w := r.watch()
	r.start()

	var ids []string
	for _, q := range []string{"dune", "dune two", "dune three"} {
		ids = append(ids, r.mustSearch(q, SortRelevance).ID)
		select {
		case <-entered:
		case <-time.After(svcWait):
			t.Fatalf("the indexer was not asked for %q", q)
		}
	}
	if msg := r.halt(); msg != "" {
		t.Fatal(msg)
	}
	w.waitClosed()
	for _, id := range ids {
		if got := w.of(id); len(got) != 1 {
			t.Errorf("run %s: %d snapshots published, want only the first", id, len(got))
		}
	}
}
