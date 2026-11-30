package engine

// White-box regression tests for review findings of M12 (block accounts):
// a top-up that races with the runner's own stop at the limit, and the
// usage of a job that left the queue before its next checkpoint.
// Sources: docs/block-accounts.md "When a block is used up", "Back in use"
// and "Crash safety"; doc.go "Failover", "Locks" and "Resume".

import (
	"context"
	"testing"
	"time"

	"downstream/internal/store"
)

// reviewServerInput is the stored definition of a server as an input that
// changes nothing; nil quota fields keep the stored values.
func reviewServerInput(s store.Server) store.ServerInput {
	return store.ServerInput{
		Name: s.Name, Host: s.Host, Port: s.Port, TLS: s.TLS, Username: s.Username,
		Connections: s.Connections, Priority: s.Priority, Enabled: s.Enabled,
	}
}

// reviewBlockServer stores an enabled server with a block of quota bytes.
// Its port is closed, but the queue of the tests is empty, so no runner
// ever dials.
func reviewBlockServer(t *testing.T, st *store.Store, quota int64) store.Server {
	t.Helper()
	pass := ""
	sv, err := st.CreateServer(t.Context(), store.ServerInput{
		Name: "Block", Host: "127.0.0.1", Port: 1, Password: &pass, Connections: 1, Enabled: true, QuotaBytes: &quota,
	})
	if err != nil {
		t.Fatalf("store.CreateServer: %v", err)
	}
	return sv
}

// runnerOf returns the runner of a server under e.mu.
func runnerOf(e *Engine, id string) *runner {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runners[id]
}

// ROADMAP M12 review, finding 1 (race): a worker books the delivery that
// uses up the block and the runner's run loop sees blockUsedUp, but
// ReloadServers raises the block before serverDown sets r.quotaUsedUp, so
// the old rule (restart only a runner with r.quotaUsedUp) leaves the runner
// down for good. The fix: ReloadServers also restarts a runner whose
// server's in-memory block was used up before the reload replaced the
// blocks and has room after it, whatever r.quotaUsedUp says. The state is
// built here without the race: the in-memory block is marked used up and
// r.quotaUsedUp stays false.
func TestReloadServersRestartsRunnerWhoseBlockWasUsedUpInMemory(t *testing.T) {
	const quota = int64(1_000_000)
	tests := []struct {
		name string
		// usedUpInMemory marks the server's in-memory block as used up
		// before the reload.
		usedUpInMemory bool
		change         func(in *store.ServerInput)
		wantRestart    bool
	}{
		{
			name:           "block raised",
			usedUpInMemory: true,
			change:         func(in *store.ServerInput) { n := 10 * quota; in.QuotaBytes = &n },
			wantRestart:    true,
		},
		{
			// A block size of 0 means no block at all: there is room.
			name:           "block removed",
			usedUpInMemory: true,
			change:         func(in *store.ServerInput) { n := int64(0); in.QuotaBytes = &n },
			wantRestart:    true,
		},
		{
			// docs/block-accounts.md "Back in use": changing only the quota of a
			// running server that still has room must not restart its runner.
			name:           "control: block raised while it was not used up",
			usedUpInMemory: false,
			change:         func(in *store.ServerInput) { n := 10 * quota; in.QuotaBytes = &n },
			wantRestart:    false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e, st := unitEngineWith(t, time.Hour)
			ctx := t.Context()
			sv := reviewBlockServer(t, st, quota)
			if err := e.ReloadServers(ctx); err != nil {
				t.Fatalf("ReloadServers: %v", err)
			}
			old := runnerOf(e, sv.ID)
			if old == nil {
				t.Fatal("no runner for the new server")
			}

			e.mu.Lock()
			b, ok := e.blocks[sv.ID]
			if !ok {
				e.mu.Unlock()
				t.Fatal("the engine has no block entry for the server")
			}
			if tc.usedUpInMemory {
				b.used = b.srv.QuotaBytes
			}
			quotaUsedUpFlag := old.quotaUsedUp
			e.mu.Unlock()
			if quotaUsedUpFlag {
				t.Fatal("test setup: r.quotaUsedUp is set; the race is that serverDown has not set it yet")
			}

			in := reviewServerInput(sv)
			tc.change(&in)
			if _, err := st.UpdateServer(ctx, sv.ID, in); err != nil {
				t.Fatalf("store.UpdateServer: %v", err)
			}
			if err := e.ReloadServers(ctx); err != nil {
				t.Fatalf("ReloadServers: %v", err)
			}

			now := runnerOf(e, sv.ID)
			if now == nil {
				t.Fatal("the server has no runner after the reload")
			}
			select {
			case <-old.done:
				if !tc.wantRestart {
					t.Error("the old runner was stopped, want it kept: only the quota changed")
				}
			default:
				if tc.wantRestart {
					t.Error("the old runner still runs: its block was used up before the top-up, so ReloadServers must replace it")
				}
			}
			if replaced := now != old; replaced != tc.wantRestart {
				t.Errorf("runner replaced = %v, want %v", replaced, tc.wantRestart)
			}

			e.sched.mu.Lock()
			entry, found := e.sched.servers[sv.ID]
			var state serverState
			if found {
				state = entry.state
			}
			e.sched.mu.Unlock()
			if !found || state != serverUsable {
				t.Errorf("scheduler entry of the server: found %v, state %v, want a usable server", found, state)
			}
			for _, w := range e.Status().Warnings {
				if w.ServerID == sv.ID && w.Kind == WarnServerQuotaUsedUp {
					t.Errorf("status still carries %+v after the top-up", w)
				}
			}
			if got, err := st.Server(ctx, sv.ID); err != nil || got.Status == store.ServerQuotaUsedUp {
				t.Errorf("stored server = status %q, err %v, want a status other than quota-used-up", got.Status, err)
			}
		})
	}
}

// pendingServer stores a disabled server with a block, so the usage of a
// job can be booked against it (SaveProgress books server_usage and
// quota_used_bytes only for servers that exist).
func pendingServer(t *testing.T, st *store.Store, quota int64) store.Server {
	t.Helper()
	pass := ""
	sv, err := st.CreateServer(t.Context(), store.ServerInput{
		Name: "Block", Host: "127.0.0.1", Port: 1, Password: &pass, Connections: 1, Enabled: false, QuotaBytes: &quota,
	})
	if err != nil {
		t.Fatalf("store.CreateServer: %v", err)
	}
	return sv
}

// bookUnsaved writes data as the segment of tk and books it as delivered by
// server without a follow-up, so no checkpoint runs: the usage stays in
// the job (j.usage) until a checkpoint takes it.
func bookUnsaved(t *testing.T, e *Engine, tk task, server string, data []byte) {
	t.Helper()
	l := unitWrite(t, e, tk, data)
	e.account(tk, func() result { return e.sched.complete(tk) }, &delivery{server: server, bytes: len(data)})
	l.release()
}

// wantStoredUsage checks what the store holds for a server: the
// server_usage total and the used amount of its block.
func wantStoredUsage(t *testing.T, st *store.Store, serverID string, want int64) {
	t.Helper()
	totals, err := st.ServerUsageTotals(t.Context(), time.Now())
	if err != nil {
		t.Fatalf("store.ServerUsageTotals: %v", err)
	}
	if got := totals[serverID].TotalBytes; got != want {
		t.Errorf("server_usage total = %d, want %d", got, want)
	}
	sv, err := st.Server(t.Context(), serverID)
	if err != nil {
		t.Fatalf("store.Server: %v", err)
	}
	if sv.QuotaUsedBytes != want {
		t.Errorf("stored QuotaUsedBytes = %d, want %d", sv.QuotaUsedBytes, want)
	}
}

// ROADMAP M12 review, finding 3: the usage a job delivered since the last
// checkpoint is not lost when the job leaves the queue first (DeleteJob ->
// forget, failJob -> finishLocked) before a checkpoint took it. unlink
// moves the job's unsaved usage into an engine-level pending usage; the
// next checkpoint, or the final one when the engine stops, saves it
// (docs/block-accounts.md "Where usage is booked": the usage is booked
// "even when the job was deleted in the meantime: the bytes were
// downloaded"). The job's rows in job_servers go with the job; the
// server's rows and its used amount stay.
func TestUsageOfJobThatLeftTheQueueIsSavedByNextCheckpoint(t *testing.T) {
	ends := []struct {
		name string
		end  func(t *testing.T, e *Engine, j *job)
	}{
		{"deleted", func(t *testing.T, e *Engine, j *job) {
			if err := e.DeleteJob(t.Context(), j.rec.ID, false); err != nil {
				t.Fatalf("DeleteJob: %v", err)
			}
		}},
		{"failed", func(t *testing.T, e *Engine, j *job) {
			e.failJob(t.Context(), j, "A test fails the job.")
			e.mu.Lock()
			_, queued := e.jobs[j.rec.ID]
			e.mu.Unlock()
			if queued {
				t.Fatal("test setup: the failed job is still in the queue")
			}
		}},
	}
	saves := []struct {
		name string
		// save makes the engine save a checkpoint; again runs another one
		// when the engine still runs afterwards.
		save  func(t *testing.T, e *Engine, stop func())
		again bool
	}{
		{"next checkpoint", func(t *testing.T, e *Engine, _ func()) {
			if err := e.checkpoint(t.Context()); err != nil {
				t.Fatalf("checkpoint: %v", err)
			}
		}, true},
		{"final checkpoint at stop", func(_ *testing.T, _ *Engine, stop func()) { stop() }, false},
	}
	for _, end := range ends {
		for _, save := range saves {
			t.Run(end.name+", saved by the "+save.name, func(t *testing.T) {
				e, st, stop := unitEngineStoppable(t, time.Hour) // no periodic checkpoint
				sv := pendingServer(t, st, 1_000_000)
				j, tasks := unitTasks(t, e, twoFileNZB, 2)
				bookUnsaved(t, e, tasks[0], sv.ID, dataA)
				want := int64(len(dataA))
				e.mu.Lock()
				unsaved := e.unsavedUsageLocked()[sv.ID]
				e.mu.Unlock()
				if unsaved != want {
					t.Fatalf("test setup: unsaved usage of the server = %d, want %d", unsaved, want)
				}

				end.end(t, e, j)
				save.save(t, e, stop)
				wantStoredUsage(t, st, sv.ID, want)

				// Saved once: a later checkpoint adds nothing.
				if save.again {
					if err := e.checkpoint(t.Context()); err != nil {
						t.Fatalf("second checkpoint: %v", err)
					}
					wantStoredUsage(t, st, sv.ID, want)
				}
			})
		}
	}
}

// docs/block-accounts.md "Crash safety": "A failed checkpoint puts the
// usage deltas back (restoreUsage), so the next checkpoint saves them."
// That holds for the pending usage of a job that is gone, too: its
// deltas cannot go back into the job, so they must go back into the
// pending usage. A checkpoint with a cancelled context fails in
// SaveProgress.
func TestPendingUsageSurvivesAFailedCheckpoint(t *testing.T) {
	e, st := unitEngineWith(t, time.Hour)
	sv := pendingServer(t, st, 1_000_000)
	j, tasks := unitTasks(t, e, twoFileNZB, 2)
	bookUnsaved(t, e, tasks[0], sv.ID, dataA)
	if err := e.DeleteJob(t.Context(), j.rec.ID, false); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := e.checkpoint(cancelled); err == nil {
		t.Error("a checkpoint with a cancelled context succeeded: the pending usage of the deleted job was not part of it")
	}
	if err := e.checkpoint(t.Context()); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	wantStoredUsage(t, st, sv.ID, int64(len(dataA)))
}
