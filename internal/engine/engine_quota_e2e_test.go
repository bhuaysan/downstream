package engine_test

// End-to-end tests of block accounts (M12): a usage counter and a quota per
// server, a stop at the limit, the two warnings, no start at the limit, the
// restart after a changed quota and the login hint. Sources: ROADMAP.md M12
// ("Decisions", "Done when"), docs/block-accounts.md and doc.go "Failover".
//
// The texts of the warnings are checked in full by the unit tests
// (quota_unit_test.go). Here the sizes are a few hundred KB, which the
// message formatter shows as "0 GB", so the tests check the fixed parts of
// the texts and leave the size to the unit tests.

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// quotaUsedUpSuffix is the end of the used-up text in docs/api.md (Status);
// the start is "<name> has used up its <size> block.".
const quotaUsedUpSuffix = " block. Downloads go on with your other servers. Top up the block and update the amount in Settings."

// quotaLoginHint is the text docs/api.md adds to a rejected login of a
// server with a block.
const quotaLoginHint = " If the block is used up, top it up and update the amount in Settings."

// ---------------------------------------------------------------------------
// Helpers.

// quotaServerWith starts a fake server that holds the articles of f for
// which keep(i) is true.
func quotaServerWith(t *testing.T, f e2eFile, keep func(i int) bool) *nntptest.Server {
	t.Helper()
	srv := nntptest.Start(t, nntptest.Config{})
	for i, a := range f.Post.Articles {
		if keep(i) {
			srv.AddArticle(a.MessageID, a.Body)
		}
	}
	return srv
}

// quotaBodyStats sums the body lengths of the articles of f that pick
// selects, and returns their number and the smallest and largest body. The
// engine counts the body length of each delivered article.
func quotaBodyStats(f e2eFile, pick func(i int) bool) (sum, smallest, largest int64, n int) {
	for i, a := range f.Post.Articles {
		if !pick(i) {
			continue
		}
		l := int64(len(a.Body))
		sum += l
		if n == 0 || l < smallest {
			smallest = l
		}
		largest = max(largest, l)
		n++
	}
	return sum, smallest, largest, n
}

func quotaAll(int) bool { return true }

// quotaInputOf is the stored definition of a server as an input that
// changes nothing (nil password and quota fields keep the stored values).
func quotaInputOf(s store.Server) store.ServerInput {
	return store.ServerInput{
		Name: s.Name, Host: s.Host, Port: s.Port, TLS: s.TLS, Username: s.Username,
		Connections: s.Connections, Priority: s.Priority, Enabled: s.Enabled,
	}
}

// quotaUpdate changes a stored server; mod edits the input that starts as
// the stored definition.
func (env *e2eEnv) quotaUpdate(t *testing.T, sv store.Server, mod func(in *store.ServerInput)) store.Server {
	t.Helper()
	in := quotaInputOf(sv)
	mod(&in)
	out, err := env.st.UpdateServer(t.Context(), sv.ID, in)
	if err != nil {
		t.Fatalf("store.UpdateServer(%s): %v", sv.Name, err)
	}
	return out
}

func (env *e2eEnv) quotaServer(t *testing.T, id string) store.Server {
	t.Helper()
	s, err := env.st.Server(t.Context(), id)
	if err != nil {
		t.Fatalf("store.Server(%s): %v", id, err)
	}
	return s
}

// quotaWarnings returns the block warnings of a server in a status.
func quotaWarnings(st engine.StatusView, serverID string) []engine.Warning {
	var out []engine.Warning
	for _, w := range st.Warnings {
		if w.ServerID == serverID && (w.Kind == engine.WarnServerQuotaLow || w.Kind == engine.WarnServerQuotaUsedUp) {
			out = append(out, w)
		}
	}
	return out
}

// quotaWaitWarning waits until the status carries a warning of kind for the
// server and returns it. docs/api.md: a server has at most one of the two
// block warnings, so the other kind must not be there.
func quotaWaitWarning(t *testing.T, r *e2eRun, kind engine.WarningKind, serverID string) engine.Warning {
	t.Helper()
	var found engine.Warning
	e2eWait(t, r, e2eWaitTimeout, fmt.Sprintf("warning %q for server %s", kind, serverID), func() (bool, string) {
		st := r.eng.Status()
		ws := quotaWarnings(st, serverID)
		if len(ws) == 1 && ws[0].Kind == kind {
			found = ws[0]
			return true, ""
		}
		return false, fmt.Sprintf("warnings %+v", st.Warnings)
	})
	return found
}

// quotaWaitNoWarning waits until the server has no block warning.
func quotaWaitNoWarning(t *testing.T, r *e2eRun, serverID string) {
	t.Helper()
	e2eWait(t, r, e2eWaitTimeout, "no block warning for server "+serverID, func() (bool, string) {
		st := r.eng.Status()
		return len(quotaWarnings(st, serverID)) == 0, fmt.Sprintf("warnings %+v", st.Warnings)
	})
}

// quotaWaitStatus waits until the stored status of the server is want.
func (env *e2eEnv) quotaWaitStatus(t *testing.T, r *e2eRun, id string, want store.ServerStatus) {
	t.Helper()
	e2eWait(t, r, e2eWaitTimeout, fmt.Sprintf("stored status %q of server %s", want, id), func() (bool, string) {
		s := env.quotaServer(t, id)
		return s.Status == want, fmt.Sprintf("status %q", s.Status)
	})
}

// quotaCheckUsedUp checks the fixed parts of the used-up text.
func quotaCheckUsedUp(t *testing.T, name string, w engine.Warning) {
	t.Helper()
	prefix := name + " has used up its "
	if w.Kind != engine.WarnServerQuotaUsedUp ||
		!strings.HasPrefix(w.Message, prefix) || !strings.HasSuffix(w.Message, quotaUsedUpSuffix) {
		t.Errorf("warning = %+v, want kind %q and a message %q<size>%q", w, engine.WarnServerQuotaUsedUp, prefix, quotaUsedUpSuffix)
	}
}

// quotaCheckLow checks the fixed parts of the low text.
func quotaCheckLow(t *testing.T, name string, w engine.Warning) {
	t.Helper()
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(name) + ` has \S+ \S+ left of its \S+ \S+ block\.$`)
	if w.Kind != engine.WarnServerQuotaLow || !re.MatchString(w.Message) {
		t.Errorf("warning = %+v, want kind %q and a message like %q", w, engine.WarnServerQuotaLow, name+" has 38 GB left of its 500 GB block.")
	}
}

// quotaWaitBooked waits until the stored used amount of the server equals
// what the job booked for it (a server that no other job used), and
// returns both. The checkpoint saves them in one transaction, so a read
// between two checkpoints finds them equal.
func (env *e2eEnv) quotaWaitBooked(t *testing.T, r *e2eRun, jobID, serverID string) (store.Server, store.ServerUsage) {
	t.Helper()
	var srv store.Server
	var use store.ServerUsage
	e2eWait(t, r, e2eWaitTimeout, "the used amount of the server to equal the bytes the job booked", func() (bool, string) {
		srv = env.quotaServer(t, serverID)
		use = store.ServerUsage{}
		list, err := env.st.JobServers(t.Context(), jobID)
		if err != nil {
			t.Fatalf("store.JobServers(%s): %v", jobID, err)
		}
		for _, u := range list {
			if u.ServerID == serverID {
				use = u
			}
		}
		return use.Bytes > 0 && srv.QuotaUsedBytes == use.Bytes, fmt.Sprintf("stored used %d, job booked %d bytes", srv.QuotaUsedBytes, use.Bytes)
	})
	return srv, use
}

// quotaTotals returns the server_usage totals of a server.
func (env *e2eEnv) quotaTotals(t *testing.T, id string) store.UsageTotals {
	t.Helper()
	m, err := env.st.ServerUsageTotals(t.Context(), time.Now())
	if err != nil {
		t.Fatalf("store.ServerUsageTotals: %v", err)
	}
	return m[id]
}

// ---------------------------------------------------------------------------
// ROADMAP M12 "Done when".

// ROADMAP M12 "Done when": the backup with a small block delivers the
// primary's 430 articles, stops at its block size with quota-used-up, the
// job goes on with the missing articles counted, and after a raised block
// size the backup is used again. docs/block-accounts.md "When a block is
// used up": the overshoot is what is in flight (connections x pipeline
// depth articles).
func TestE2EQuotaBackupStopsAtLimitAndComesBack(t *testing.T) {
	env := e2eNewEnv(t)
	const conns = 2
	// What the engine may deliver after the booking that reaches the limit:
	// one article per worker in flight (docs/block-accounts.md). A worker
	// that starts a fetch between that booking and the cancellation of the
	// workers adds at most one more per worker, so the bounds below allow
	// twice the documented overshoot to stay deterministic.
	const inFlight = conns * nntp.DefaultPipelineDepth

	big := e2eNewFile("big.bin", 800_000, 4_000, 1201)      // 200 articles
	second := e2eNewFile("second.bin", 40_000, 4_000, 1202) // 10 articles, only on the backup
	odd := func(i int) bool { return i%2 == 1 }
	// The primary lacks every odd article of big and all of second.
	primary := quotaServerWith(t, big, func(i int) bool { return !odd(i) })
	backup := e2eFakeServer(t, nntptest.Config{}, big, second)
	sumLacked, smallest, largest, lacked := quotaBodyStats(big, odd)
	if lacked != 100 {
		t.Fatalf("test setup: %d articles lacking on the primary, want 100", lacked)
	}
	// A block of about 30 articles: it runs out long before the 100 articles
	// the primary lacks are done.
	quota := sumLacked * 30 / int64(lacked)

	env.addServer(t, primary, "Primary", 0, conns)
	bv := env.addServerInput(t, store.ServerInput{
		Name: "Backup", Host: backup.Host(), Port: backup.Port(),
		Connections: conns, Priority: 1, Enabled: true, QuotaBytes: &quota,
	})

	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "block", big)})
	// Without par2 a job with missing articles ends as failed (doc.go "End
	// of a download"); it ends only once the backup is no candidate.
	env.waitState(t, r, added.ID, store.StateFailed, e2eWaitTimeout)

	// The backup stopped: its BODY count stays where it is, and it is a
	// little above what the block holds, far below the 100 articles asked.
	bodies := e2eWaitStable(t, r, backup, 500*time.Millisecond)
	minBodies := int((quota + largest - 1) / largest)
	maxBodies := int((quota+smallest-1)/smallest) + 2*inFlight
	if bodies < minBodies || bodies > maxBodies {
		t.Errorf("backup received %d BODY commands, want %d to %d (block of %d bytes, overshoot of at most %d articles)",
			bodies, minBodies, maxBodies, quota, 2*inFlight)
	}

	// The stored used amount reached the block and overshot by at most what
	// was in flight; it equals what the job booked for the backup.
	srv, use := env.quotaWaitBooked(t, r, added.ID, bv.ID)
	if srv.QuotaUsedBytes < quota {
		t.Errorf("stored QuotaUsedBytes = %d, want at least the block size %d", srv.QuotaUsedBytes, quota)
	}
	if limit := quota + int64(2*inFlight)*largest; srv.QuotaUsedBytes > limit {
		t.Errorf("stored QuotaUsedBytes = %d, want at most %d (block plus the articles in flight)", srv.QuotaUsedBytes, limit)
	}
	if got := env.quotaTotals(t, bv.ID).TotalBytes; got != srv.QuotaUsedBytes {
		t.Errorf("server_usage total = %d, want the used amount %d", got, srv.QuotaUsedBytes)
	}

	// The articles the backup did not deliver are missing.
	job := env.job(t, added.ID)
	if job.MissingArticles <= 0 || job.MissingArticles != lacked-use.Articles {
		t.Errorf("MissingArticles = %d, want %d (the %d lacking on the primary minus the %d the backup delivered) and above 0",
			job.MissingArticles, lacked-use.Articles, lacked, use.Articles)
	}

	// Status and stored status.
	env.quotaWaitStatus(t, r, bv.ID, store.ServerQuotaUsedUp)
	w := quotaWaitWarning(t, r, engine.WarnServerQuotaUsedUp, bv.ID)
	quotaCheckUsedUp(t, "Backup", w)
	if st := r.eng.Status(); e2eHasWarning(st, engine.WarnNoServer, "") {
		t.Errorf("Status().Warnings = %+v, a used-up block must not look like no server at all", st.Warnings)
	}

	// Back in use: the block is raised, ReloadServers starts the backup
	// again (doc.go "Failover": a server's state changes in ReloadServers),
	// and a job that needs it completes.
	raised := srv.QuotaUsedBytes + quota
	env.quotaUpdate(t, bv, func(in *store.ServerInput) { in.QuotaBytes = &raised })
	e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
	quotaWaitNoWarning(t, r, bv.ID)

	added2 := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "second", second)})
	job2 := env.waitCompleted(t, r, added2.ID)
	env.assertFile(t, added2.ID, second)
	if job2.MissingArticles != 0 {
		t.Errorf("second job MissingArticles = %d, want 0", job2.MissingArticles)
	}
	if got := e2eBodies(backup); got < bodies+second.segments() {
		t.Errorf("backup received %d BODY commands in all, want at least %d (%d before + the %d of the second job)",
			got, bodies+second.segments(), bodies, second.segments())
	}
	// The runner that was started from quota-used-up saves ok when it
	// delivers (docs/block-accounts.md "Back in use").
	env.quotaWaitStatus(t, r, bv.ID, store.ServerOK)
	if ws := quotaWarnings(r.eng.Status(), bv.ID); len(ws) != 0 {
		t.Errorf("block warnings after the restart = %+v, want none (plenty left)", ws)
	}
	r.stop(t)
}

// ROADMAP M12 "Low and used up": the low warning shows when less than 10 %
// of the block is left, and only then; the block is not used up, so the
// server goes on and the job completes. Exactly the block size is used up
// (the last article reaches it).
func TestE2EQuotaLowWarning(t *testing.T) {
	tests := []struct {
		name string
		// quotaOf returns the block size for a job of total body bytes.
		quotaOf func(total int64) int64
		want    engine.WarningKind // "" for no block warning
	}{
		{name: "plenty left", quotaOf: func(total int64) int64 { return 3 * total }},
		{name: "5 % left is low", quotaOf: func(total int64) int64 { return total + total/20 }, want: engine.WarnServerQuotaLow},
		// docs/block-accounts.md: used up when used >= the block size.
		{name: "the last article uses it up", quotaOf: func(total int64) int64 { return total }, want: engine.WarnServerQuotaUsedUp},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			f := e2eNewFile("low.bin", 160_000, 4_000, 1301) // 40 articles
			total, _, _, _ := quotaBodyStats(f, quotaAll)
			primary := nntptest.Start(t, nntptest.Config{}) // holds nothing
			backup := e2eFakeServer(t, nntptest.Config{}, f)
			q := tc.quotaOf(total)
			env.addServer(t, primary, "Primary", 0, 2)
			bv := env.addServerInput(t, store.ServerInput{
				Name: "Backup", Host: backup.Host(), Port: backup.Port(),
				Connections: 2, Priority: 1, Enabled: true, QuotaBytes: &q,
			})

			r := env.start(t)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "low", f)})
			job := env.waitCompleted(t, r, added.ID)
			env.assertFile(t, added.ID, f)
			if job.MissingArticles != 0 {
				t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
			}
			srv, _ := env.quotaWaitBooked(t, r, added.ID, bv.ID)
			if srv.QuotaUsedBytes != total {
				t.Fatalf("stored QuotaUsedBytes = %d, want %d (the body bytes of all %d articles)", srv.QuotaUsedBytes, total, f.segments())
			}

			switch tc.want {
			case "":
				quotaWaitNoWarning(t, r, bv.ID)
				if s := env.quotaServer(t, bv.ID); s.Status == store.ServerQuotaUsedUp {
					t.Errorf("stored status = %q, want a server with plenty left to keep its status", s.Status)
				}
			case engine.WarnServerQuotaLow:
				quotaCheckLow(t, "Backup", quotaWaitWarning(t, r, engine.WarnServerQuotaLow, bv.ID))
				if s := env.quotaServer(t, bv.ID); s.Status == store.ServerQuotaUsedUp {
					t.Errorf("stored status = %q, want the status of a server that still has room", s.Status)
				}
			case engine.WarnServerQuotaUsedUp:
				quotaCheckUsedUp(t, "Backup", quotaWaitWarning(t, r, engine.WarnServerQuotaUsedUp, bv.ID))
				env.quotaWaitStatus(t, r, bv.ID, store.ServerQuotaUsedUp)
			}
			r.stop(t)
		})
	}
}

// docs/block-accounts.md "When a block is used up": low is also shown for a
// server that is already low when the engine starts (Run reads the stored
// used amount), without any download.
func TestE2EQuotaLowAtStart(t *testing.T) {
	env := e2eNewEnv(t)
	srv := nntptest.Start(t, nntptest.Config{})
	quota, used := int64(1_000_000), int64(960_000) // 4 % left
	sv := env.addServerInput(t, store.ServerInput{
		Name: "Block", Host: srv.Host(), Port: srv.Port(), Connections: 1, Priority: 0, Enabled: true,
		QuotaBytes: &quota, QuotaUsedBytes: &used,
	})
	r := env.start(t)
	quotaCheckLow(t, "Block", quotaWaitWarning(t, r, engine.WarnServerQuotaLow, sv.ID))
	r.stop(t)
}

// docs/block-accounts.md: "Without a block nothing is counted against one".
// A server with block size 0 is no block account, whatever its used amount
// says: it is never stopped and has no block warning.
func TestE2EQuotaZeroIsNoBlock(t *testing.T) {
	env := e2eNewEnv(t)
	f := e2eNewFile("plain.bin", 40_000, 4_000, 1401)
	srv := e2eFakeServer(t, nntptest.Config{}, f)
	zero, used := int64(0), int64(5_000_000_000)
	sv := env.addServerInput(t, store.ServerInput{
		Name: "Plain", Host: srv.Host(), Port: srv.Port(), Connections: 2, Priority: 0, Enabled: true,
		QuotaBytes: &zero, QuotaUsedBytes: &used,
	})
	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "plain", f)})
	env.waitCompleted(t, r, added.ID)
	env.assertFile(t, added.ID, f)
	if ws := quotaWarnings(r.eng.Status(), sv.ID); len(ws) != 0 {
		t.Errorf("block warnings = %+v, want none for a server without a block", ws)
	}
	r.stop(t)
	if got := env.quotaServer(t, sv.ID); got.QuotaUsedBytes != used || got.Status == store.ServerQuotaUsedUp {
		t.Errorf("server = used %d status %q, want the used amount %d untouched and no quota-used-up", got.QuotaUsedBytes, got.Status, used)
	}
}

// ---------------------------------------------------------------------------
// No start at the limit, and back in use.

// quotaAtLimitSetup stores a primary that holds nothing and a backup that
// holds every file, whose block is q bytes with used already stored. It
// returns the backup's record.
func quotaAtLimitSetup(t *testing.T, env *e2eEnv, q, used int64, files ...e2eFile) (*nntptest.Server, store.Server) {
	t.Helper()
	primary := nntptest.Start(t, nntptest.Config{})
	backup := e2eFakeServer(t, nntptest.Config{}, files...)
	env.addServer(t, primary, "Primary", 0, 2)
	bv := env.addServerInput(t, store.ServerInput{
		Name: "Block", Host: backup.Host(), Port: backup.Port(), Connections: 2, Priority: 1, Enabled: true,
		QuotaBytes: &q, QuotaUsedBytes: &used,
	})
	return backup, bv
}

// ROADMAP M12 "Low and used up": a server whose used amount is already at
// the limit is not started (at Run); status quota-used-up and the warning
// show it. The job cannot use it, so its articles are missing.
func TestE2EQuotaNotStartedAtLimit(t *testing.T) {
	const q = int64(1_000_000)
	tests := []struct {
		name string
		used int64
	}{
		{name: "used equals the block", used: q},
		{name: "used above the block", used: q + 1},
		{name: "used far above the block", used: 10 * q},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			f := e2eNewFile("limit.bin", 40_000, 4_000, 1501)
			backup, bv := quotaAtLimitSetup(t, env, q, tc.used, f)

			r := env.start(t)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "limit", f)})
			job := env.waitState(t, r, added.ID, store.StateFailed, e2eWaitTimeout)
			if job.MissingArticles != f.segments() {
				t.Errorf("MissingArticles = %d, want all %d: nobody else has them", job.MissingArticles, f.segments())
			}

			if got := backup.Stats().Accepted; got != 0 {
				t.Errorf("backup accepted %d connections, want 0: a server at its limit is not started", got)
			}
			if got := e2eBodies(backup); got != 0 {
				t.Errorf("backup received %d BODY commands, want 0", got)
			}
			env.quotaWaitStatus(t, r, bv.ID, store.ServerQuotaUsedUp)
			quotaCheckUsedUp(t, "Block", quotaWaitWarning(t, r, engine.WarnServerQuotaUsedUp, bv.ID))
			if st := r.eng.Status(); e2eHasWarning(st, engine.WarnNoServer, "") {
				t.Errorf("Status().Warnings = %+v, a used-up server still counts as configured", st.Warnings)
			}
			if got := env.quotaServer(t, bv.ID).QuotaUsedBytes; got != tc.used {
				t.Errorf("stored QuotaUsedBytes = %d, want %d unchanged", got, tc.used)
			}
			r.stop(t)
		})
	}
}

// ROADMAP M12 "Back in use": ReloadServers starts the server again when its
// block size or used amount changes so that something is left. A passed
// connection test alone does not (docs/block-accounts.md "Back in use": the
// "r.failed && status ok" rule does not apply to a used-up server).
func TestE2EQuotaReloadStartsServerOnlyWithRoom(t *testing.T) {
	const q = int64(1_000_000)
	zero, raised := int64(0), 10*q
	tests := []struct {
		name   string
		change func(in *store.ServerInput)
	}{
		{name: "lower the used amount", change: func(in *store.ServerInput) { in.QuotaUsedBytes = &zero }},
		{name: "raise the block size", change: func(in *store.ServerInput) { in.QuotaBytes = &raised }},
		// A block size of 0 means no block at all.
		{name: "remove the block", change: func(in *store.ServerInput) { in.QuotaBytes = &zero }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			f1 := e2eNewFile("first.bin", 40_000, 4_000, 1601)
			f2 := e2eNewFile("second.bin", 40_000, 4_000, 1602)
			f3 := e2eNewFile("third.bin", 40_000, 4_000, 1603)
			backup, bv := quotaAtLimitSetup(t, env, q, q, f1, f2, f3)

			r := env.start(t)
			first := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "first", f1)})
			env.waitState(t, r, first.ID, store.StateFailed, e2eWaitTimeout)
			env.quotaWaitStatus(t, r, bv.ID, store.ServerQuotaUsedUp)

			// What a successful connection test saves. The server stays out
			// of use, and the engine puts its status back (docs/block-accounts.md:
			// the status is saved when the stored one differs).
			if err := env.st.SetServerStatus(t.Context(), bv.ID, store.ServerOK, time.Now()); err != nil {
				t.Fatalf("store.SetServerStatus: %v", err)
			}
			e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
			second := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "second", f2)})
			env.waitState(t, r, second.ID, store.StateFailed, e2eWaitTimeout)
			if got := backup.Stats().Accepted; got != 0 {
				t.Fatalf("backup accepted %d connections after a passed connection test, want 0: the block is still used up", got)
			}
			env.quotaWaitStatus(t, r, bv.ID, store.ServerQuotaUsedUp)
			quotaCheckUsedUp(t, "Block", quotaWaitWarning(t, r, engine.WarnServerQuotaUsedUp, bv.ID))

			// Something is left now: the server starts.
			env.quotaUpdate(t, bv, tc.change)
			e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
			quotaWaitNoWarning(t, r, bv.ID)
			third := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "third", f3)})
			env.waitCompleted(t, r, third.ID)
			env.assertFile(t, third.ID, f3)
			if got := backup.Stats().Accepted; got == 0 {
				t.Error("backup accepted no connection after something was left in its block")
			}
			env.quotaWaitStatus(t, r, bv.ID, store.ServerOK)
			r.stop(t)
		})
	}
}

// ---------------------------------------------------------------------------
// A quota change of a running server.

// docs/block-accounts.md "Back in use": changing only the quota of a
// running server that still has room does not restart its runner (the
// quota is not part of serverKey): its connections stay, the in-memory used
// amount and the low warning follow the new block size.
func TestE2EQuotaChangeOfRunningServerKeepsConnections(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 800_000, 4_000, 1701) // 200 articles
	b := e2eNewFile("b.bin", 40_000, 4_000, 1702)  // 10 articles
	srv := e2eFakeServer(t, nntptest.Config{}, a, b)
	totalA, _, _, _ := quotaBodyStats(a, quotaAll)
	totalB, _, _, _ := quotaBodyStats(b, quotaAll)
	q0 := 4 * (totalA + totalB)
	sv := env.addServerInput(t, store.ServerInput{
		Name: "Block", Host: srv.Host(), Port: srv.Port(), Connections: 2, Priority: 0, Enabled: true,
		QuotaBytes: &q0,
	})

	r := env.start(t)
	addedA := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "a", a)})
	env.waitCompleted(t, r, addedA.ID)
	used, _ := env.quotaWaitBooked(t, r, addedA.ID, sv.ID)
	if ws := quotaWarnings(r.eng.Status(), sv.ID); len(ws) != 0 {
		t.Fatalf("block warnings = %+v, want none while a quarter of the block is used", ws)
	}
	accepted := srv.Stats().Accepted
	if accepted == 0 {
		t.Fatal("server accepted no connection for the first job")
	}

	// The block shrinks so that only a little more than job b needs is left
	// (less than 10 %): low, not used up, no restart.
	q1 := used.QuotaUsedBytes + totalB*13/10
	env.quotaUpdate(t, sv, func(in *store.ServerInput) { in.QuotaBytes = &q1 })
	e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
	quotaCheckLow(t, "Block", quotaWaitWarning(t, r, engine.WarnServerQuotaLow, sv.ID))

	// Job b fits into what is left: the server delivers it over the
	// connections it already has.
	addedB := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "b", b)})
	env.waitCompleted(t, r, addedB.ID)
	env.assertFile(t, addedB.ID, b)
	if got := srv.Stats().Accepted; got != accepted {
		t.Errorf("server accepted %d connections, want %d: a quota change must not restart the runner", got, accepted)
	}
	quotaCheckLow(t, "Block", quotaWaitWarning(t, r, engine.WarnServerQuotaLow, sv.ID))
	if s := env.quotaServer(t, sv.ID); s.Status == store.ServerQuotaUsedUp {
		t.Errorf("stored status = %q, want the server to be in use", s.Status)
	}

	// A larger block clears the warning, again without a restart.
	q2 := 100 * q1
	env.quotaUpdate(t, sv, func(in *store.ServerInput) { in.QuotaBytes = &q2 })
	e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
	quotaWaitNoWarning(t, r, sv.ID)
	if got := srv.Stats().Accepted; got != accepted {
		t.Errorf("server accepted %d connections after the block was raised, want %d", got, accepted)
	}
	r.stop(t)
}

// ---------------------------------------------------------------------------
// Restart and history delete.

// ROADMAP M12 "Done when": usage survives a restart and a history delete.
// The used amount of the server and its server_usage rows are kept when the
// engine stops and a new one starts on the same database, and when the
// history entry of the job that paid for them is deleted. A new engine
// counts on from the stored amount.
func TestE2EQuotaUsageSurvivesRestartAndHistoryDelete(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("a.bin", 80_000, 4_000, 1801)
	b := e2eNewFile("b.bin", 40_000, 4_000, 1802)
	srv := e2eFakeServer(t, nntptest.Config{}, a, b)
	totalA, _, _, _ := quotaBodyStats(a, quotaAll)
	totalB, _, _, _ := quotaBodyStats(b, quotaAll)
	q := 100 * (totalA + totalB)
	sv := env.addServerInput(t, store.ServerInput{
		Name: "Block", Host: srv.Host(), Port: srv.Port(), Connections: 2, Priority: 0, Enabled: true,
		QuotaBytes: &q,
	})

	r1 := env.start(t)
	addedA := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "a", a)})
	env.waitCompleted(t, r1, addedA.ID)
	env.quotaWaitBooked(t, r1, addedA.ID, sv.ID)
	r1.stop(t)

	checkKept := func(when string, wantUsed int64) {
		t.Helper()
		if got := env.quotaServer(t, sv.ID).QuotaUsedBytes; got != wantUsed {
			t.Errorf("%s: stored QuotaUsedBytes = %d, want %d", when, got, wantUsed)
		}
		tot := env.quotaTotals(t, sv.ID)
		if tot.TotalBytes != wantUsed {
			t.Errorf("%s: server_usage total = %d, want %d", when, tot.TotalBytes, wantUsed)
		}
		// docs/block-accounts.md "Day key": the checkpoint books its usage
		// at its own day, which is today here.
		if tot.TodayBytes != wantUsed || tot.MonthBytes != wantUsed {
			t.Errorf("%s: today %d, this month %d, want both %d", when, tot.TodayBytes, tot.MonthBytes, wantUsed)
		}
	}
	if totalA <= 0 {
		t.Fatal("test setup: file a has no bytes")
	}
	checkKept("after the engine stopped", totalA)

	// A new engine on the same database: nothing is lost, nothing counted
	// twice.
	r2 := env.start(t)
	r2.waitRunning(t)
	checkKept("after the restart", totalA)

	// Deleting the history entry deletes the job's own rows, not the
	// server's usage.
	if _, _, err := env.st.DeleteHistory(t.Context(), addedA.ID); err != nil {
		t.Fatalf("store.DeleteHistory: %v", err)
	}
	if list, err := env.st.JobServers(t.Context(), addedA.ID); err != nil || len(list) != 0 {
		t.Fatalf("JobServers after the history delete = %v, %v, want no rows (setup check)", list, err)
	}
	checkKept("after the history delete", totalA)

	// The new engine counts on from the stored amount.
	addedB := e2eAdd(t, r2.eng, engine.AddRequest{Data: e2eNZB(t, "b", b)})
	env.waitCompleted(t, r2, addedB.ID)
	env.assertFile(t, addedB.ID, b)
	env.quotaWaitStatusUsed(t, r2, sv.ID, totalA+totalB)
	r2.stop(t)
	checkKept("after the second job", totalA+totalB)
}

// quotaWaitStatusUsed waits until the stored used amount is want.
func (env *e2eEnv) quotaWaitStatusUsed(t *testing.T, r *e2eRun, id string, want int64) {
	t.Helper()
	e2eWait(t, r, e2eWaitTimeout, fmt.Sprintf("stored QuotaUsedBytes of server %s to be %d", id, want), func() (bool, string) {
		got := env.quotaServer(t, id).QuotaUsedBytes
		return got == want, fmt.Sprintf("used %d", got)
	})
}

// ROADMAP M12 "Decisions": a server used up before a restart is not started
// after it, and deleting the history entry of the job that used it up does
// not give it back.
func TestE2EQuotaUsedUpServerStaysStoppedAfterRestart(t *testing.T) {
	env := e2eNewEnv(t)
	big := e2eNewFile("big.bin", 400_000, 4_000, 1901) // 100 articles
	other := e2eNewFile("other.bin", 40_000, 4_000, 1902)
	third := e2eNewFile("third.bin", 40_000, 4_000, 1903)
	odd := func(i int) bool { return i%2 == 1 }
	primary := quotaServerWith(t, big, func(i int) bool { return !odd(i) })
	backup := e2eFakeServer(t, nntptest.Config{}, big, other, third)
	sumLacked, _, _, lacked := quotaBodyStats(big, odd)
	quota := sumLacked * 20 / int64(lacked)
	env.addServer(t, primary, "Primary", 0, 2)
	bv := env.addServerInput(t, store.ServerInput{
		Name: "Backup", Host: backup.Host(), Port: backup.Port(),
		Connections: 2, Priority: 1, Enabled: true, QuotaBytes: &quota,
	})

	r1 := env.start(t)
	addedBig := e2eAdd(t, r1.eng, engine.AddRequest{Data: e2eNZB(t, "big", big)})
	env.waitState(t, r1, addedBig.ID, store.StateFailed, e2eWaitTimeout)
	env.quotaWaitStatus(t, r1, bv.ID, store.ServerQuotaUsedUp)
	r1.stop(t)

	stored := env.quotaServer(t, bv.ID)
	if stored.QuotaUsedBytes < quota || stored.Status != store.ServerQuotaUsedUp {
		t.Fatalf("after the stop: stored used %d (block %d), status %q, want the block used up and status quota-used-up",
			stored.QuotaUsedBytes, quota, stored.Status)
	}
	accepted, bodies := backup.Stats().Accepted, e2eBodies(backup)
	if accepted == 0 {
		t.Fatal("test setup: the backup was never used")
	}

	r2 := env.start(t)
	quotaCheckUsedUp(t, "Backup", quotaWaitWarning(t, r2, engine.WarnServerQuotaUsedUp, bv.ID))
	addedOther := e2eAdd(t, r2.eng, engine.AddRequest{Data: e2eNZB(t, "other", other)})
	env.waitState(t, r2, addedOther.ID, store.StateFailed, e2eWaitTimeout)

	if _, _, err := env.st.DeleteHistory(t.Context(), addedBig.ID); err != nil {
		t.Fatalf("store.DeleteHistory: %v", err)
	}
	if got := env.quotaServer(t, bv.ID); got.QuotaUsedBytes != stored.QuotaUsedBytes {
		t.Errorf("after the history delete: QuotaUsedBytes = %d, want %d unchanged", got.QuotaUsedBytes, stored.QuotaUsedBytes)
	}
	// A new engine run reads the used amount from the store, so a delete
	// of history must not have changed what it sees: the next job fails
	// as well.
	addedThird := e2eAdd(t, r2.eng, engine.AddRequest{Data: e2eNZB(t, "third", third)})
	env.waitState(t, r2, addedThird.ID, store.StateFailed, e2eWaitTimeout)

	if got := backup.Stats().Accepted; got != accepted {
		t.Errorf("backup accepted %d connections, want %d: it must not be started again after the restart", got, accepted)
	}
	if got := e2eBodies(backup); got != bodies {
		t.Errorf("backup received %d BODY commands, want %d: it must not be asked after the restart", got, bodies)
	}
	if got := env.quotaServer(t, bv.ID).Status; got != store.ServerQuotaUsedUp {
		t.Errorf("stored status = %q, want %q", got, store.ServerQuotaUsedUp)
	}
	r2.stop(t)
}

// ---------------------------------------------------------------------------
// Login hint.

// docs/block-accounts.md "Login hint": a server with a block whose login is
// rejected adds the hint to its server-login-failed warning; one without a
// block keeps the plain text. A block that is already low shows only the
// login warning ("not shown while the server has a login or reachability
// warning").
func TestE2EQuotaLoginHint(t *testing.T) {
	const plain = "Blocknews rejected the login. Check the username and password."
	q, usedLow := int64(1_000_000), int64(990_000)
	zero := int64(0)
	tests := []struct {
		name  string
		quota *int64
		used  *int64
		want  string
	}{
		{name: "block", quota: &q, want: plain + quotaLoginHint},
		{name: "no block", quota: &zero, want: plain},
		{name: "block that is nearly used up", quota: &q, used: &usedLow, want: plain + quotaLoginHint},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			f := e2eNewFile("login.bin", 40_000, 4_000, 2001)
			srv := e2eFakeServer(t, nntptest.Config{TLS: true, Username: "user", Password: "right"}, f)
			sv, _ := env.addTLSServer(t, srv, "Blocknews", 0, 1, "user", "wrong")
			env.quotaUpdate(t, sv, func(in *store.ServerInput) { in.QuotaBytes, in.QuotaUsedBytes = tc.quota, tc.used })

			r := env.start(t)
			e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "login", f)})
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
			if ws := quotaWarnings(r.eng.Status(), sv.ID); len(ws) != 0 {
				t.Errorf("block warnings = %+v next to the login warning, want none", ws)
			}
			r.stop(t)
		})
	}
}
