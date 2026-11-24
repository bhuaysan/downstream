package engine

import (
	"testing"
	"time"

	"downstream/internal/store"
)

// ReloadServers decides from the stored status it reads while it holds
// the engine mutex. A runner stores its failed login (serverDown) before
// it marks itself failed under that mutex, so a failure stored while
// ReloadServers waits for the mutex is never reset with a stale "ok"
// (ROADMAP M3, carried over: one extra failed login).
func TestReloadServersSeesFailureStoredMeanwhile(t *testing.T) {
	e, st := unitEngineWith(t, time.Hour)
	ctx := t.Context()
	pass := ""
	sv, err := st.CreateServer(ctx, store.ServerInput{
		Name: "Fake", Host: "127.0.0.1", Port: 1, Password: &pass, Connections: 1, Enabled: true,
	})
	if err != nil {
		t.Fatalf("store.CreateServer: %v", err)
	}
	if err := st.SetServerStatus(ctx, sv.ID, store.ServerOK, time.Now()); err != nil {
		t.Fatalf("store.SetServerStatus: %v", err)
	}
	// The queue is empty, so the runner never dials.
	if err := e.ReloadServers(ctx); err != nil {
		t.Fatalf("ReloadServers: %v", err)
	}
	e.mu.Lock()
	r := e.runners[sv.ID]
	e.mu.Unlock()
	if r == nil {
		t.Fatal("no runner for the new server")
	}

	e.mu.Lock()
	done := make(chan error, 1)
	go func() { done <- e.ReloadServers(ctx) }()
	time.Sleep(100 * time.Millisecond) // ReloadServers waits for e.mu
	if err := st.SetServerStatus(ctx, sv.ID, store.ServerLoginFailed, time.Now()); err != nil {
		e.mu.Unlock()
		t.Fatalf("store.SetServerStatus: %v", err)
	}
	r.failed = true
	e.mu.Unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ReloadServers: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReloadServers did not return")
	}

	e.mu.Lock()
	same, failed := e.runners[sv.ID] == r, r.failed
	e.mu.Unlock()
	if !same || !failed {
		t.Errorf("after the reload: same runner %v, failed %v; want the failed runner kept", same, failed)
	}
}
