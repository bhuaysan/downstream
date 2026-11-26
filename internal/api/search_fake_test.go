package api

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/search"
)

// errFakeUnset is what a fakeSearcher method returns when the test did not
// configure it, so an unexpected call shows up as a clear failure.
var errFakeUnset = errors.New("fakeSearcher: method not configured by the test")

// fakeCall is one recorded call of a fakeSearcher method.
type fakeCall struct {
	Method string
	Args   []string
}

// fakeSearcher implements Searcher for the handler tests, because the real
// search.Service needs live indexers. Each method returns what the test
// configured with the set* methods and records its arguments. Subscribe
// hands out one buffered channel per call; publish sends to all of them and
// closeSubs closes them, as search.Service does when Run returns. It is
// safe for concurrent use.
type fakeSearcher struct {
	mu sync.Mutex

	searchSnap   search.Snapshot
	searchErr    error
	snapshotSnap search.Snapshot
	snapshotErr  error
	retrySnap    search.Snapshot
	retryErr     error
	grabbed      search.Grabbed
	grabErr      error
	caps         indexer.Caps
	capsErr      error

	calls  []fakeCall
	subs   map[int]chan search.Snapshot
	nextID int
	closed bool
}

var _ Searcher = (*fakeSearcher)(nil)

func newFakeSearcher() *fakeSearcher {
	return &fakeSearcher{
		searchErr:   errFakeUnset,
		snapshotErr: errFakeUnset,
		retryErr:    errFakeUnset,
		grabErr:     errFakeUnset,
		capsErr:     errFakeUnset,
		subs:        map[int]chan search.Snapshot{},
	}
}

func (f *fakeSearcher) setSearch(s search.Snapshot, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searchSnap, f.searchErr = s, err
}

func (f *fakeSearcher) setSnapshot(s search.Snapshot, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshotSnap, f.snapshotErr = s, err
}

func (f *fakeSearcher) setRetry(s search.Snapshot, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retrySnap, f.retryErr = s, err
}

func (f *fakeSearcher) setGrab(g search.Grabbed, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.grabbed, f.grabErr = g, err
}

func (f *fakeSearcher) setCaps(c indexer.Caps, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.caps, f.capsErr = c, err
}

func (f *fakeSearcher) record(method string, args ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fakeCall{Method: method, Args: args})
}

// callsOf returns the recorded calls of one method, in call order.
func (f *fakeSearcher) callsOf(method string) []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeCall
	for _, c := range f.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeSearcher) Search(_ context.Context, raw string, sort search.Sort) (search.Snapshot, error) {
	f.record("Search", raw, string(sort))
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.searchSnap, f.searchErr
}

func (f *fakeSearcher) Snapshot(_ context.Context, id string) (search.Snapshot, error) {
	f.record("Snapshot", id)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snapshotSnap, f.snapshotErr
}

func (f *fakeSearcher) Retry(_ context.Context, searchID, indexerID string) (search.Snapshot, error) {
	f.record("Retry", searchID, indexerID)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.retrySnap, f.retryErr
}

func (f *fakeSearcher) Grab(_ context.Context, resultID string) (search.Grabbed, error) {
	f.record("Grab", resultID)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.grabbed, f.grabErr
}

func (f *fakeSearcher) RefreshCaps(_ context.Context, indexerID string) (indexer.Caps, error) {
	f.record("RefreshCaps", indexerID)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.caps, f.capsErr
}

// Subscribe returns a new buffered channel. After closeSubs it returns a
// closed channel, as search.Service does after Run returned.
func (f *fakeSearcher) Subscribe() (<-chan search.Snapshot, func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan search.Snapshot, 64)
	if f.closed {
		close(ch)
		return ch, func() {}
	}
	id := f.nextID
	f.nextID++
	f.subs[id] = ch
	return ch, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.subs, id)
	}
}

// subscribers is the number of open subscriptions.
func (f *fakeSearcher) subscribers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.subs)
}

// waitSubscribers waits until at least n subscriptions are open.
func (f *fakeSearcher) waitSubscribers(t *testing.T, n int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for f.subscribers() < n {
		if time.Now().After(deadline) {
			t.Fatalf("%d search subscriptions after %v, want %d: GET /api/events must subscribe to Deps.Search (events.go)",
				f.subscribers(), timeout, n)
		}
		time.Sleep(pollEvery)
	}
}

// publish sends s to every open subscription.
func (f *fakeSearcher) publish(t *testing.T, s search.Snapshot) {
	t.Helper()
	f.mu.Lock()
	subs := make([]chan search.Snapshot, 0, len(f.subs))
	for _, ch := range f.subs {
		subs = append(subs, ch)
	}
	f.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- s:
		case <-time.After(5 * time.Second):
			t.Fatal("a search subscriber did not take a snapshot within 5s")
		}
	}
}

// closeSubs closes every subscription channel.
func (f *fakeSearcher) closeSubs() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	f.closed = true
	for id, ch := range f.subs {
		close(ch)
		delete(f.subs, id)
	}
}
