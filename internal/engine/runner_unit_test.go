package engine

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// doc.go "Failover": a 502 counts toward failing a server whether it came
// from a recovery probe or ended a work session (an account that answers
// DATE but refuses every BODY). maxRefusedProbes in a row, without a
// delivery in between, refuse the account for good; a delivery or any
// other error starts the count again.
func TestRefusals(t *testing.T) {
	refused := fmt.Errorf("body: %w", nntp.ErrServiceUnavailable)
	other := errors.New("dial tcp: connection refused")
	tests := []struct {
		name string
		// steps: "502", "other" or "delivered".
		steps []string
		want  []bool // note's result per step; ignored for "delivered"
	}{
		{
			name:  "six 502 in a row",
			steps: []string{"502", "502", "502", "502", "502", "502"},
			want:  []bool{false, false, false, false, false, true},
		},
		{
			name:  "a delivery starts again",
			steps: []string{"502", "502", "502", "502", "502", "delivered", "502", "502", "502", "502", "502", "502"},
			want:  []bool{false, false, false, false, false, false, false, false, false, false, false, true},
		},
		{
			name:  "another error starts again",
			steps: []string{"502", "502", "502", "502", "502", "other", "502", "502", "502", "502", "502", "502"},
			want:  []bool{false, false, false, false, false, false, false, false, false, false, false, true},
		},
		{
			name:  "seven in a row stay refused",
			steps: []string{"502", "502", "502", "502", "502", "502", "502"},
			want:  []bool{false, false, false, false, false, true, true},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var c refusals
			for i, s := range tc.steps {
				var got bool
				switch s {
				case "delivered":
					c.reset()
					continue
				case "502":
					got = c.note(refused)
				default:
					got = c.note(other)
				}
				if got != tc.want[i] {
					t.Errorf("step %d (%s): note = %v, want %v", i, s, got, tc.want[i])
				}
			}
		})
	}
}

// runner.go run: a work session that ends unreachable because of 502
// replies counts toward refusing the account. With five 502 replies
// already counted, one work session whose BODY commands all get 502 (here
// because the fake answers 502 at the greeting, which the pool returns
// for every BODY) makes the server failed ("refused the service")
// instead of unreachable.
func TestRunnerFailsServerAfter502Session(t *testing.T) {
	e, st := unitEngineWith(t, time.Hour)
	ctx := t.Context()
	fake := nntptest.Start(t, nntptest.Config{Greeting: 502})
	pass := ""
	sv, err := st.CreateServer(ctx, store.ServerInput{
		Name: "Refusing", Host: "127.0.0.1", Port: fake.Port(), Password: &pass, Connections: 1, Enabled: true,
	})
	if err != nil {
		t.Fatalf("store.CreateServer: %v", err)
	}
	if _, err := e.AddNZB(ctx, AddRequest{Data: []byte(twoFileNZB)}); err != nil {
		t.Fatalf("AddNZB: %v", err)
	}

	rctx, cancel := context.WithCancel(ctx)
	r := &runner{e: e, srv: sv, cancel: cancel, done: make(chan struct{})}
	r.refused.n.Store(maxRefusedProbes - 1)
	e.mu.Lock()
	e.runners[sv.ID] = r
	e.mu.Unlock()
	e.sched.setServers([]schedServer{{ID: sv.ID, Priority: 0}})
	go func() {
		defer close(r.done)
		r.run(rctx)
	}()
	defer r.stop()

	deadline := time.Now().Add(15 * time.Second)
	for {
		s := e.Status()
		for _, w := range s.Warnings {
			switch {
			case w.ServerID != sv.ID:
			case w.Kind == WarnServerLoginFailed:
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("server not failed after a 502 session; warnings %+v", s.Warnings)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
