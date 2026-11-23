package nntp_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
)

func TestPool_WaiterWokenWhenConnDies(t *testing.T) {
	// pool.go Pool doc: "A caller waiting for a free slot is woken when one
	// frees up, including a slot held by a request whose caller gave up".
	//
	// Setup: one connection, one slot. Caller A's request is abandoned while
	// the server stalls, so the slot stays held and nobody is left to call
	// release. Caller B waits for that slot. When the Conn then dies, B must
	// be woken at once, the dead conn dropped and a new one dialed. The idle
	// timeout is one minute, so the janitor cannot rescue B within the test.
	const (
		readTimeout = 150 * time.Millisecond
		slack       = 500 * time.Millisecond
		bDeadline   = 5 * time.Second
	)
	tests := []struct {
		name string
		// cfgReadTimeout is the client's ReadTimeout; 0 keeps the default
		// of 60 s, so that only the server can end the connection.
		cfgReadTimeout time.Duration
		// kill ends the connection; it returns the time from which the
		// bound is measured and the bound itself.
		kill func(srv *nntptest.Server, aSent time.Time) (from time.Time, bound time.Duration)
	}{
		{
			name: "server drops the connection",
			kill: func(srv *nntptest.Server, _ time.Time) (time.Time, time.Duration) {
				srv.CloseConnections()
				return time.Now(), slack
			},
		},
		{
			name:           "read timeout fails the connection",
			cfgReadTimeout: readTimeout,
			kill: func(_ *nntptest.Server, aSent time.Time) (time.Time, time.Duration) {
				// The server stays silent; nothing to do but wait.
				return aSent, readTimeout + slack
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := nntptest.Start(t, nntptest.Config{})
			srv.AddArticle("a@x", crlfBody("a", 3))
			want := crlfBody("b", 3)
			srv.AddArticle("b@x", want)
			cfg := clientConfig(srv)
			cfg.MaxConns = 1
			cfg.PipelineDepth = 1
			cfg.IdleTimeout = time.Minute
			cfg.ReadTimeout = tc.cfgReadTimeout
			p := newPool(t, cfg)

			// A's reply stalls part-way; A gives up while it is pending.
			srv.StallNext(1)
			actx, acancel := context.WithCancel(testCtx(t))
			aDone := make(chan error, 1)
			go func() {
				_, err := p.Body(actx, "a@x", nil)
				aDone <- err
			}()
			waitCommands(t, srv, "BODY", 1)
			aSent := time.Now()
			acancel()
			select {
			case err := <-aDone:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("abandoned Body err = %v, want context.Canceled", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("cancelled Body did not return")
			}

			// B has to wait for A's slot. The context deadline makes a
			// missing wake-up fail the test instead of hanging it.
			bctx, bcancel := context.WithTimeout(t.Context(), bDeadline)
			defer bcancel()
			type result struct {
				body []byte
				err  error
				at   time.Time
			}
			bDone := make(chan result, 1)
			go func() {
				body, err := p.Body(bctx, "b@x", nil)
				bDone <- result{body, err, time.Now()}
			}()
			time.Sleep(30 * time.Millisecond)
			select {
			case r := <-bDone:
				t.Fatalf("B returned (%v) before the connection died, want it to wait for A's slot", r.err)
			default:
			}

			from, bound := tc.kill(srv, aSent)
			r := <-bDone
			if r.err != nil {
				t.Fatalf("B Body: %v, want success on a new connection (waiter not woken when the conn died)", r.err)
			}
			if !bytes.Equal(r.body, want) {
				t.Errorf("B body = %q, want %q", r.body, want)
			}
			if got := r.at.Sub(from); got > bound {
				t.Errorf("B succeeded %v after the connection died, want within %v", got, bound)
			}
			if got := srv.Stats().Accepted; got != 2 {
				t.Errorf("Accepted = %d, want 2 (the dead conn and one new conn)", got)
			}
		})
	}
}
