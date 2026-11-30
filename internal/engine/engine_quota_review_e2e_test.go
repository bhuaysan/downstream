package engine_test

// End-to-end regression tests for review findings of M12 (block accounts):
// the stored status after a top-up, the usage of a job deleted before its
// checkpoint, and the login hint of a server whose block was removed while
// it ran. Sources: docs/block-accounts.md ("Back in use", "Where usage is
// booked", "Login hint") and doc.go "Failover" and "Resume".

import (
	"fmt"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// ---------------------------------------------------------------------------
// Finding 2: a top-up saves status ok at once.

// docs/block-accounts.md "Back in use": ReloadServers starts a used-up
// server again when something is left. The status must not stay
// quota-used-up until its first delivered segment: ReloadServers saves ok
// when it restarts such a server (after it stopped the old runner), so the
// UI shows the server as working as soon as the reload returned, before
// any job is added. A change that leaves nothing left keeps the status.
func TestE2EQuotaReloadSavesOKOfRestartedServer(t *testing.T) {
	const q = int64(1_000_000)
	same, zero, raised, stillShort, justBelow := q, int64(0), 10*q, q+1, q-1
	tests := []struct {
		name   string
		change func(in *store.ServerInput)
		want   store.ServerStatus
	}{
		{name: "lower the used amount", change: func(in *store.ServerInput) { in.QuotaUsedBytes = &zero }, want: store.ServerOK},
		{name: "used amount one byte below the block", change: func(in *store.ServerInput) { in.QuotaUsedBytes = &justBelow }, want: store.ServerOK},
		{name: "raise the block size", change: func(in *store.ServerInput) { in.QuotaBytes = &raised }, want: store.ServerOK},
		{name: "remove the block", change: func(in *store.ServerInput) { in.QuotaBytes = &zero }, want: store.ServerOK},
		// Control: one byte of room is room; the block is still used up
		// when the new size is not above the used amount.
		{name: "block unchanged, still used up", change: func(in *store.ServerInput) { in.QuotaBytes = &same }, want: store.ServerQuotaUsedUp},
		{name: "raise the block by one byte", change: func(in *store.ServerInput) { in.QuotaBytes = &stillShort }, want: store.ServerOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			f := e2eNewFile("topup.bin", 40_000, 4_000, 2201)
			_, bv := quotaAtLimitSetup(t, env, q, q, f)

			r := env.start(t)
			env.quotaWaitStatus(t, r, bv.ID, store.ServerQuotaUsedUp) // not started at the limit
			env.quotaUpdate(t, bv, tc.change)
			e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })

			// No waiting: the status is saved before ReloadServers returns.
			if got := env.quotaServer(t, bv.ID).Status; got != tc.want {
				t.Errorf("stored status right after ReloadServers = %q, want %q", got, tc.want)
			}
			// One byte of room is also low, so only the used-up warning must go.
			for _, w := range quotaWarnings(r.eng.Status(), bv.ID) {
				if tc.want == store.ServerOK && w.Kind == engine.WarnServerQuotaUsedUp {
					t.Errorf("status still carries %+v after the top-up", w)
				}
			}
			r.stop(t)
		})
	}
}

// The same for a server the engine itself stopped at its limit: after the
// top-up ReloadServers stops the old runner and saves ok, so the status
// that the old runner saved (quota-used-up) is not left in place.
func TestE2EQuotaReloadSavesOKOfServerStoppedByQuota(t *testing.T) {
	env := e2eNewEnv(t)
	big := e2eNewFile("big.bin", 400_000, 4_000, 2211) // 100 articles
	primary := nntptest.Start(t, nntptest.Config{})    // holds nothing
	backup := e2eFakeServer(t, nntptest.Config{}, big)
	total, _, _, n := quotaBodyStats(big, quotaAll)
	quota := total * 10 / int64(n)
	env.addServer(t, primary, "Primary", 0, 2)
	bv := env.addServerInput(t, store.ServerInput{
		Name: "Backup", Host: backup.Host(), Port: backup.Port(),
		Connections: 2, Priority: 1, Enabled: true, QuotaBytes: &quota,
	})

	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "stopped", big)})
	env.waitState(t, r, added.ID, store.StateFailed, e2eWaitTimeout)
	env.quotaWaitStatus(t, r, bv.ID, store.ServerQuotaUsedUp)
	quotaWaitWarning(t, r, engine.WarnServerQuotaUsedUp, bv.ID)
	// Everything is saved before the top-up, so the new block is above
	// what the stored amount says.
	env.quotaWaitBooked(t, r, added.ID, bv.ID)

	raised := 100 * total
	env.quotaUpdate(t, bv, func(in *store.ServerInput) { in.QuotaBytes = &raised })
	e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })

	if got := env.quotaServer(t, bv.ID).Status; got != store.ServerOK {
		t.Errorf("stored status right after ReloadServers = %q, want %q", got, store.ServerOK)
	}
	if ws := quotaWarnings(r.eng.Status(), bv.ID); len(ws) != 0 {
		t.Errorf("block warnings after the top-up = %+v, want none", ws)
	}
	r.stop(t)
}

// ---------------------------------------------------------------------------
// Finding 3: the usage of a deleted job is not lost.

// docs/block-accounts.md "Where usage is booked": usage is booked "even
// when the job was deleted in the meantime: the bytes were downloaded".
// With no periodic checkpoint (long FlushInterval) and a file that does not
// finish, nothing the job delivered is saved when the user deletes it; the
// final checkpoint at stop must still book it into server_usage and the
// used amount of the block. DeleteJob does not checkpoint; the stored usage
// must be at least what the job showed (Engine.Job adds the unsaved usage)
// right before the delete.
func TestE2EQuotaUsageOfDeletedJobIsSaved(t *testing.T) {
	env := e2eNewEnv(t)
	big := e2eNewFile("big.bin", 2_400_000, 4_000, 2301) // 600 articles
	// A delay on every response keeps the download far from its end.
	srv := e2eFakeServer(t, nntptest.Config{Delay: 10 * time.Millisecond}, big)
	total, _, largest, _ := quotaBodyStats(big, quotaAll)
	quota := 10 * total
	sv := env.addServerInput(t, store.ServerInput{
		Name: "Block", Host: srv.Host(), Port: srv.Port(), Connections: 2, Priority: 0, Enabled: true,
		QuotaBytes: &quota,
	})

	r := e2eRunEngine(t, env.newEngine(func(d *engine.Deps) { d.FlushInterval = time.Hour }))
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "deleted", big)})

	// Wait until the job has booked a few articles. Engine.Job counts the
	// usage that no checkpoint has saved yet.
	var booked int64
	e2eWait(t, r, e2eWaitTimeout, "the job to book some articles for the server", func() (bool, string) {
		booked = 0
		for _, u := range e2eDetail(t, r, added.ID).Servers {
			if u.ServerID == sv.ID {
				booked = u.Bytes
			}
		}
		return booked >= 20*largest, fmt.Sprintf("%d bytes booked", booked)
	})
	if got := env.quotaServer(t, sv.ID).QuotaUsedBytes; got != 0 {
		t.Fatalf("test setup: %d bytes were already saved before the delete; the usage must still be unsaved", got)
	}
	if got := env.quotaTotals(t, sv.ID).TotalBytes; got != 0 {
		t.Fatalf("test setup: server_usage holds %d bytes before the delete, want 0", got)
	}

	e2eMust(t, r, "DeleteJob", func() error { return r.eng.DeleteJob(t.Context(), added.ID, true) })
	r.stop(t)

	got := env.quotaServer(t, sv.ID).QuotaUsedBytes
	if got < booked {
		t.Errorf("stored QuotaUsedBytes = %d, want at least the %d bytes the job had booked before it was deleted", got, booked)
	}
	if limit := int64(e2eBodies(srv)) * largest; got > limit {
		t.Errorf("stored QuotaUsedBytes = %d, want at most %d (%d BODY commands of at most %d bytes)", got, limit, e2eBodies(srv), largest)
	}
	if tot := env.quotaTotals(t, sv.ID).TotalBytes; tot != got {
		t.Errorf("server_usage total = %d, want the used amount %d", tot, got)
	}
}

// ---------------------------------------------------------------------------
// Finding 4: a removed block shows no login hint.

// docs/block-accounts.md "Login hint": only a server with a block
// (QuotaBytes > 0) gets the hint. When the block is removed (size 0) or
// changed while the server runs, ReloadServers does not restart the runner
// (the quota is not part of serverKey), so a login rejected later must use
// the block as it is now, not the one the runner started with. The server
// refuses every login, and nothing dials before the job is added.
func TestE2EQuotaLoginHintFollowsBlockChangeOfRunningServer(t *testing.T) {
	const plain = "Blocknews rejected the login. Check the username and password."
	q0, zero, q1 := int64(1_000_000), int64(0), int64(5_000_000)
	tests := []struct {
		name     string
		startQ   int64
		changeTo int64
		want     string
	}{
		{name: "block removed", startQ: q0, changeTo: zero, want: plain},
		// Controls: the hint follows the block that exists now.
		{name: "block resized", startQ: q0, changeTo: q1, want: plain + quotaLoginHint},
		{name: "block added", startQ: zero, changeTo: q0, want: plain + quotaLoginHint},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			f := e2eNewFile("hint.bin", 40_000, 4_000, 2401)
			srv := e2eFakeServer(t, nntptest.Config{
				TLS: true, Username: "user", Password: "right", RefuseLoginFrom: 1,
			}, f)
			sv, _ := env.addTLSServer(t, srv, "Blocknews", 0, 1, "user", "right")
			env.quotaUpdate(t, sv, func(in *store.ServerInput) { in.QuotaBytes = &tc.startQ })

			r := env.start(t)
			r.waitRunning(t)
			if got := srv.Stats().Accepted; got != 0 {
				t.Fatalf("test setup: the server accepted %d connections before the job was added", got)
			}
			env.quotaUpdate(t, sv, func(in *store.ServerInput) { in.QuotaBytes = &tc.changeTo })
			e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
			if got := srv.Stats().Accepted; got != 0 {
				t.Fatalf("test setup: the server accepted %d connections after the reload, want 0 (the reload must not dial)", got)
			}

			e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "hint", f)})
			var w engine.Warning
			e2eWait(t, r, e2eWaitTimeout, "the login-failed warning", func() (bool, string) {
				st := r.eng.Status()
				for _, x := range st.Warnings {
					if x.Kind == engine.WarnServerLoginFailed && x.ServerID == sv.ID {
						w = x
						return true, ""
					}
				}
				return false, fmt.Sprintf("warnings %+v", st.Warnings)
			})
			if w.Message != tc.want {
				t.Errorf("warning message = %q, want %q", w.Message, tc.want)
			}
			env.quotaWaitStatus(t, r, sv.ID, store.ServerLoginFailed)
			r.stop(t)
		})
	}
}
