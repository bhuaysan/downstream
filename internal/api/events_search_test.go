package api

import (
	"encoding/json"
	"testing"
	"time"
)

// events.go events: every search.Snapshot from Deps.Search.Subscribe
// becomes "event: search.snapshot" with the searchSnapshotDTO (docs/api.md
// "Events"). The data is the same DTO as POST /api/search returns.
func TestEventsSearchSnapshot(t *testing.T) {
	fake := newFakeSearcher()
	env := newEnv(t, envOpts{search: fake})
	c := env.openSSE(t)
	fake.waitSubscribers(t, 1, 5*time.Second)

	fake.publish(t, fullSnapshot())
	frame := c.next(t, "search.snapshot", 10*time.Second, event("search.snapshot", "s-full"))
	checkFullSnapshot(t, []byte(frame.Data))

	fake.publish(t, emptySnapshot())
	frame = c.next(t, "search.snapshot for the empty run", 10*time.Second, event("search.snapshot", "s-empty"))
	checkEmptySnapshot(t, []byte(frame.Data))
	c.assertWellFormed(t)
}

// Every open stream gets the snapshots.
func TestEventsSearchSnapshotReachesAllClients(t *testing.T) {
	fake := newFakeSearcher()
	env := newEnv(t, envOpts{search: fake})
	a := env.openSSE(t)
	b := env.openSSE(t)
	fake.waitSubscribers(t, 2, 5*time.Second)

	fake.publish(t, emptySnapshot())
	for name, c := range map[string]*sseClient{"first": a, "second": b} {
		frame := c.next(t, name+" client: search.snapshot", 10*time.Second, event("search.snapshot", "s-empty"))
		var m map[string]any
		if err := json.Unmarshal([]byte(frame.Data), &m); err != nil || m["query"] != "nothing" {
			t.Errorf("%s client: data = %s, want the empty snapshot", name, frame.Data)
		}
	}
}

// events.go events: "The stream ends when ... the search service closes
// its subscription (the browser then reconnects)".
func TestEventsStreamEndsWhenSearchSubscriptionCloses(t *testing.T) {
	fake := newFakeSearcher()
	env := newEnv(t, envOpts{search: fake})
	c := env.openSSE(t)
	env.waitInflight(t, 1, 2*time.Second)
	fake.waitSubscribers(t, 1, 5*time.Second)

	fake.closeSubs()
	c.waitClosed(t, 5*time.Second)
	env.waitInflight(t, 0, 2*time.Second)
}

// The handler ends its search subscription when the client leaves, so the
// service does not keep a dead subscriber.
func TestEventsUnsubscribesFromSearch(t *testing.T) {
	fake := newFakeSearcher()
	env := newEnv(t, envOpts{search: fake})
	c := env.openSSE(t)
	fake.waitSubscribers(t, 1, 5*time.Second)

	c.close()
	env.waitInflight(t, 0, 2*time.Second)
	if n := fake.subscribers(); n != 0 {
		t.Errorf("%d search subscriptions left after the client disconnected, want 0", n)
	}
}
