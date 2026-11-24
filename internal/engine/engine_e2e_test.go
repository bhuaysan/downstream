package engine_test

import (
	"bytes"
	"fmt"
	"os"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/nzb"
	"downstream/internal/store"
)

// ROADMAP M2 "Done when": the end-to-end test downloads a file through
// nntptest and its SHA-256 matches the original.
func TestE2EBasicDownload(t *testing.T) {
	env := e2eNewEnv(t)
	// Sizes are not multiples of the part size, so the last part is short.
	a := e2eNewFile("data.bin", 300_123, 16_384, 1)
	b := e2eNewFile("extra.bin", 200_007, 16_384, 2)
	srv := e2eFakeServer(t, nntptest.Config{}, a, b)
	sv := env.addServer(t, srv, "Primary", 0, 4)

	r := env.start(t)
	evs := e2eSubscribe(t, r.eng, nil)

	const title = "Basic/Release 2024"
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, title, a, b), Source: store.SourceUpload})

	// commands.go AddRequest.Name: "" uses the NZB title meta value.
	if added.Name != title {
		t.Errorf("AddNZB Name = %q, want the title %q", added.Name, title)
	}
	// AddRequest.Category: "" means Default.
	if added.Category != "Default" {
		t.Errorf("AddNZB Category = %q, want Default", added.Category)
	}
	if added.Source != store.SourceUpload {
		t.Errorf("AddNZB Source = %q, want %q", added.Source, store.SourceUpload)
	}
	if added.Position != 0 {
		t.Errorf("AddNZB Position = %d, want 0 (only job)", added.Position)
	}
	if added.State != store.StateQueued && added.State != store.StateDownloading {
		t.Errorf("AddNZB State = %q, want queued (or downloading if it started at once)", added.State)
	}
	if added.TotalArticles != e2eSegments(a, b) {
		t.Errorf("AddNZB TotalArticles = %d, want %d", added.TotalArticles, e2eSegments(a, b))
	}
	if added.SizeBytes != e2eNZBBytes(a, b) {
		t.Errorf("AddNZB SizeBytes = %d, want %d (sum of NZB segment bytes)", added.SizeBytes, e2eNZBBytes(a, b))
	}
	if added.AddedAt.IsZero() {
		t.Error("AddNZB AddedAt is zero")
	}

	job := env.waitCompleted(t, r, added.ID)

	env.assertFile(t, added.ID, a)
	env.assertFile(t, added.ID, b)

	// commands.go AddNZB: the job dir is <sanitized name>.<first 8
	// characters of the job id>.
	if len(added.ID) < 8 {
		t.Fatalf("job id %q is shorter than 8 characters", added.ID)
	}
	if want := nzb.SanitizeFileName(title) + "." + added.ID[:8]; job.Dir != want {
		t.Errorf("job Dir = %q, want %q", job.Dir, want)
	}
	// store.Job: Position -1 once the job has left the queue.
	if job.Position != -1 {
		t.Errorf("finished job Position = %d, want -1", job.Position)
	}
	if job.MissingArticles != 0 {
		t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
	}
	if job.TotalArticles != e2eSegments(a, b) {
		t.Errorf("TotalArticles = %d, want %d", job.TotalArticles, e2eSegments(a, b))
	}

	// events.go: job.removed when a job leaves the queue, history.added
	// when it finished.
	evs.waitFor(t, r, "job.removed for the finished job", e2eJobRemoved(added.ID))
	evs.waitFor(t, r, "history.added (completed) for the finished job", e2eHistoryAdded(added.ID, store.StateCompleted))

	// Every segment was fetched exactly once.
	if got, want := e2eBodies(srv), e2eSegments(a, b); got != want {
		t.Errorf("server received %d BODY commands, want %d (one per segment)", got, want)
	}

	// docs/api.md: GET /api/jobs/{id} works for finished jobs.
	d := e2eDetail(t, r, added.ID)
	if d.Job.ID != added.ID || d.Job.State != store.StateCompleted || d.Job.Position != -1 {
		t.Errorf("detail job = id %q state %q position %d, want %q completed -1", d.Job.ID, d.Job.State, d.Job.Position, added.ID)
	}
	if d.Job.DoneBytes != d.Job.SizeBytes {
		t.Errorf("detail DoneBytes = %d, want SizeBytes %d", d.Job.DoneBytes, d.Job.SizeBytes)
	}
	if len(d.Files) != 2 {
		t.Fatalf("detail has %d files, want 2", len(d.Files))
	}
	for i, f := range []e2eFile{a, b} {
		got := d.Files[i]
		if got.Name != f.Name || got.Kind != "other" || got.HeldBack || got.SizeBytes != f.nzbBytes() {
			t.Errorf("detail file %d = %+v, want name %q kind other, not held back, SizeBytes %d", i, got, f.Name, f.nzbBytes())
		}
	}
	if len(d.Servers) != 1 {
		t.Fatalf("detail has %d server usages, want 1: %+v", len(d.Servers), d.Servers)
	}
	if u := d.Servers[0]; u.ServerID != sv.ID || u.ServerName != "Primary" || u.Articles != e2eSegments(a, b) || u.Bytes <= 0 {
		t.Errorf("server usage = %+v, want id %s name Primary, %d articles, bytes > 0", u, sv.ID, e2eSegments(a, b))
	}

	q := e2eQueue(t, r)
	for _, j := range q.Jobs {
		if j.ID == added.ID {
			t.Errorf("finished job %s is still in Queue()", added.ID)
		}
	}
}

// ROADMAP M2 "Done when": failover to a backup server. CLAUDE.md "Server
// order": on 430 try the next server; doc.go "Failover": lower tiers only
// get segments from their failover queue.
func TestE2EFailoverAcrossTiers(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 250_000, 10_000, 11)
	b := e2eNewFile("data.nfo", 40_000, 10_000, 12)

	primary := nntptest.Start(t, nntptest.Config{})
	lacked := 0
	for i, art := range a.Post.Articles {
		if i%3 == 1 {
			lacked++
			continue
		}
		primary.AddArticle(art.MessageID, art.Body)
	}
	for i, art := range b.Post.Articles {
		if i == 0 || i == b.segments()-1 {
			lacked++
			continue
		}
		primary.AddArticle(art.MessageID, art.Body)
	}
	backup := e2eFakeServer(t, nntptest.Config{}, a, b)
	pv := env.addServer(t, primary, "Primary", 0, 2)
	bv := env.addServer(t, backup, "Backup", 1, 2)

	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "failover", a, b)})
	job := env.waitCompleted(t, r, added.ID)

	env.assertFile(t, added.ID, a)
	env.assertFile(t, added.ID, b)
	if job.MissingArticles != 0 {
		t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
	}
	total := e2eSegments(a, b)
	if got := e2eBodies(primary); got != total {
		t.Errorf("primary received %d BODY commands, want %d (each segment once)", got, total)
	}
	// The backup only gets what the primary missed, nothing fresh.
	if got := e2eBodies(backup); got != lacked {
		t.Errorf("backup received %d BODY commands, want %d (the articles the primary lacked)", got, lacked)
	}

	d := e2eDetail(t, r, added.ID)
	usage := map[string]engine.ServerUsageView{}
	for _, u := range d.Servers {
		usage[u.ServerID] = u
	}
	if u := usage[pv.ID]; u.Articles != total-lacked || u.ServerName != "Primary" {
		t.Errorf("primary usage = %+v, want %d articles named Primary", u, total-lacked)
	}
	if u := usage[bv.ID]; u.Articles != lacked || u.ServerName != "Backup" {
		t.Errorf("backup usage = %+v, want %d articles named Backup", u, lacked)
	}
}

// doc.go "Failover": servers with the same priority share a tier and its
// load; a 430 moves the segment to another untried server of that tier.
func TestE2ESameTierLoadSharing(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("shared.bin", 300_000, 10_000, 21)
	even := nntptest.Start(t, nntptest.Config{})
	odd := nntptest.Start(t, nntptest.Config{})
	evens := 0
	for i, art := range a.Post.Articles {
		if i%2 == 0 {
			evens++
			even.AddArticle(art.MessageID, art.Body)
		} else {
			odd.AddArticle(art.MessageID, art.Body)
		}
	}
	ev := env.addServer(t, even, "Even", 0, 2)
	ov := env.addServer(t, odd, "Odd", 0, 2)

	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "shared", a)})
	job := env.waitCompleted(t, r, added.ID)

	env.assertFile(t, added.ID, a)
	if job.MissingArticles != 0 {
		t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
	}
	total := a.segments()
	if got := e2eBodies(even) + e2eBodies(odd); got > 2*total {
		t.Errorf("servers received %d BODY commands together, want at most %d (each segment at most once per server)", got, 2*total)
	}
	d := e2eDetail(t, r, added.ID)
	usage := map[string]int{}
	for _, u := range d.Servers {
		usage[u.ServerID] = u.Articles
	}
	if usage[ev.ID] != evens || usage[ov.ID] != total-evens {
		t.Errorf("articles per server = even %d, odd %d; want %d and %d", usage[ev.ID], usage[ov.ID], evens, total-evens)
	}
}

// doc.go "End of a download": completed when no segment is missing or the
// job has a par2 index file, failed otherwise. A segment is missing only
// when every usable server missed it.
func TestE2EMissingEverywhere(t *testing.T) {
	tests := []struct {
		name      string
		withPar2  bool
		wantState store.JobState
	}{
		{name: "no par2 index fails", withPar2: false, wantState: store.StateFailed},
		{name: "par2 index can repair so it completes", withPar2: true, wantState: store.StateCompleted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			const partSize = 8_000
			const gone = 3
			data := e2eNewFile("data.bin", 80_000, partSize, 31)
			files := []e2eFile{data}
			if tc.withPar2 {
				files = append(files, e2eNewFile("data.par2", 5_000, partSize, 32))
			}
			primary := nntptest.Start(t, nntptest.Config{})
			backup := nntptest.Start(t, nntptest.Config{})
			for _, f := range files {
				for i, art := range f.Post.Articles {
					if f.Name == "data.bin" && i == gone {
						continue
					}
					primary.AddArticle(art.MessageID, art.Body)
					backup.AddArticle(art.MessageID, art.Body)
				}
			}
			env.addServer(t, primary, "Primary", 0, 2)
			env.addServer(t, backup, "Backup", 1, 2)

			r := env.start(t)
			evs := e2eSubscribe(t, r.eng, nil)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "missing", files...)})
			job := env.waitState(t, r, added.ID, tc.wantState, e2eWaitTimeout)

			if job.MissingArticles != 1 {
				t.Errorf("MissingArticles = %d, want 1", job.MissingArticles)
			}
			if job.Position != -1 {
				t.Errorf("Position = %d, want -1", job.Position)
			}
			if tc.wantState == store.StateFailed && job.FailureReason == "" {
				t.Error("failed job has no FailureReason")
			}
			evs.waitFor(t, r, "history.added "+string(tc.wantState), e2eHistoryAdded(added.ID, tc.wantState))
			evs.waitFor(t, r, "job.removed", e2eJobRemoved(added.ID))

			// Each server was asked for the missing segment exactly once.
			if got, want := e2eBodies(primary), e2eSegments(files...); got != want {
				t.Errorf("primary received %d BODY commands, want %d", got, want)
			}
			if got := e2eBodies(backup); got != 1 {
				t.Errorf("backup received %d BODY commands, want 1 (only the segment the primary missed)", got)
			}

			// The rest of the file is intact; the gap does not spill over.
			got, err := os.ReadFile(env.filePath(t, added.ID, data.Name))
			if err != nil {
				t.Fatalf("read data.bin: %v", err)
			}
			if len(got) != len(data.Data) {
				t.Fatalf("data.bin has %d bytes, want %d (pre-allocated to =ybegin size)", len(got), len(data.Data))
			}
			lo, hi := gone*partSize, (gone+1)*partSize
			if !bytes.Equal(got[:lo], data.Data[:lo]) || !bytes.Equal(got[hi:], data.Data[hi:]) {
				t.Error("data.bin differs from the original outside the missing segment")
			}
			for _, f := range files[1:] {
				env.assertFile(t, added.ID, f)
			}
		})
	}
}

// engine.go Deps.TLSConfig: the base TLS config for servers with TLS on,
// cloned per server with ServerName = host. A correct login over TLS
// downloads normally.
func TestE2ETLSLogin(t *testing.T) {
	env := e2eNewEnv(t)
	a := e2eNewFile("data.bin", 150_000, 10_000, 40)
	srv := e2eFakeServer(t, nntptest.Config{TLS: true, Username: "user", Password: "right"}, a)
	sv, _ := env.addTLSServer(t, srv, "Secure", 0, 2, "user", "right")

	r := env.start(t)
	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "tls", a)})
	job := env.waitCompleted(t, r, added.ID)

	env.assertFile(t, added.ID, a)
	if job.MissingArticles != 0 {
		t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
	}
	if got := srv.Stats().Commands["AUTHINFO"]; got == 0 {
		t.Error("server received no AUTHINFO: the stored login was not used")
	}
	if got := e2eBodies(srv); got != a.segments() {
		t.Errorf("server received %d BODY commands, want %d", got, a.segments())
	}
	for _, w := range r.eng.Status().Warnings {
		if w.ServerID == sv.ID {
			t.Errorf("unexpected warning for a working server: %+v", w)
		}
	}
}

// doc.go "Failover" (server states as decided for M2): a server whose
// login is rejected is failed and not a candidate; an unreachable server
// stays a candidate; with no server usable or unreachable nothing is
// marked missing and the engine waits. views.go: status warnings.
// ErrInsecureAuth (credentials on plain text) shows as login failed.
func TestE2EServerDown(t *testing.T) {
	loginRejected := []struct {
		name string
		tls  bool
	}{
		{name: "wrong password over TLS", tls: true},
		{name: "credentials on plain text", tls: false},
	}
	for _, tc := range loginRejected {
		t.Run("login rejected, backup takes over: "+tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("data.bin", 120_000, 10_000, 41)
			primary := e2eFakeServer(t, nntptest.Config{TLS: tc.tls, Username: "user", Password: "right"}, a)
			backup := e2eFakeServer(t, nntptest.Config{}, a)
			var pv store.Server
			if tc.tls {
				pv, _ = env.addTLSServer(t, primary, "Primary", 0, 2, "user", "wrong")
			} else {
				wrong := "wrong"
				pv = env.addServerInput(t, store.ServerInput{
					Name: "Primary", Host: primary.Host(), Port: primary.Port(),
					Username: "user", Password: &wrong, Connections: 2, Priority: 0, Enabled: true,
				})
			}
			env.addServer(t, backup, "Backup", 1, 2)

			r := env.start(t)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "login", a)})
			job := env.waitCompleted(t, r, added.ID)

			env.assertFile(t, added.ID, a)
			if job.MissingArticles != 0 {
				t.Errorf("MissingArticles = %d, want 0 (a server that is down does not count)", job.MissingArticles)
			}
			if got := e2eBodies(primary); got != 0 {
				t.Errorf("primary answered %d BODY commands without a login", got)
			}
			if st := r.eng.Status(); !e2eHasWarning(st, engine.WarnServerLoginFailed, pv.ID) {
				t.Errorf("Status().Warnings = %+v, want %q for server %s", st.Warnings, engine.WarnServerLoginFailed, pv.ID)
			}
		})
	}

	t.Run("only server rejects login, job waits until the password is fixed", func(t *testing.T) {
		if testing.Short() {
			t.Skip("waits 2.5 s")
		}
		env := e2eNewEnv(t)
		a := e2eNewFile("data.bin", 60_000, 10_000, 42)
		srv := e2eFakeServer(t, nntptest.Config{TLS: true, Username: "user", Password: "right"}, a)
		sv, in := env.addTLSServer(t, srv, "Only", 0, 2, "user", "wrong")

		r := env.start(t)
		added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "login", a)})
		e2eWait(t, r, 10*time.Second, "a login-failed warning", func() (bool, string) {
			st := r.eng.Status()
			return e2eHasWarning(st, engine.WarnServerLoginFailed, sv.ID), fmt.Sprintf("warnings %+v", st.Warnings)
		})
		auth := srv.Stats().Commands["AUTHINFO"]
		time.Sleep(2500 * time.Millisecond)

		job := env.job(t, added.ID)
		if e2eTerminal(job.State) || job.MissingArticles != 0 {
			t.Fatalf("job state %q with %d missing articles, want it still waiting with 0 missing (no server is usable or unreachable)",
				job.State, job.MissingArticles)
		}
		// nntp.ErrAuthFailed: never retry it in a loop.
		if got := srv.Stats().Commands["AUTHINFO"]; got != auth {
			t.Errorf("AUTHINFO commands grew from %d to %d while the login is known to fail", auth, got)
		}
		if st := r.eng.Status(); !e2eHasWarning(st, engine.WarnServerLoginFailed, sv.ID) {
			t.Errorf("Status().Warnings = %+v, want %q for server %s", st.Warnings, engine.WarnServerLoginFailed, sv.ID)
		}

		// commands.go ReloadServers: a changed server is restarted and its
		// down state cleared.
		right := "right"
		in.Password = &right
		if _, err := env.st.UpdateServer(t.Context(), sv.ID, in); err != nil {
			t.Fatalf("store.UpdateServer: %v", err)
		}
		e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
		job = env.waitCompleted(t, r, added.ID)
		env.assertFile(t, added.ID, a)
		if job.MissingArticles != 0 {
			t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
		}
		if st := r.eng.Status(); e2eHasWarning(st, engine.WarnServerLoginFailed, sv.ID) {
			t.Errorf("Status().Warnings = %+v still reports the fixed login as failed", st.Warnings)
		}
	})

	t.Run("only server unreachable, job waits until the server is fixed", func(t *testing.T) {
		if testing.Short() {
			t.Skip("waits for the unreachable state")
		}
		env := e2eNewEnv(t)
		a := e2eNewFile("data.bin", 60_000, 10_000, 43)
		good := e2eFakeServer(t, nntptest.Config{}, a)
		in := store.ServerInput{
			Name: "Only", Host: "127.0.0.1", Port: e2eClosedPort(t),
			Connections: 2, Priority: 0, Enabled: true,
		}
		sv := env.addServerInput(t, in)

		r := env.start(t)
		added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "unreachable", a)})
		// worker.go maxTransient: after 5 transient errors in a row the
		// server counts as unreachable.
		e2eWait(t, r, 15*time.Second, "a server-unreachable warning", func() (bool, string) {
			st := r.eng.Status()
			return e2eHasWarning(st, engine.WarnServerUnreachable, sv.ID), fmt.Sprintf("warnings %+v", st.Warnings)
		})
		time.Sleep(500 * time.Millisecond)
		job := env.job(t, added.ID)
		if e2eTerminal(job.State) || job.MissingArticles != 0 {
			t.Fatalf("job state %q with %d missing articles, want it still waiting with 0 missing", job.State, job.MissingArticles)
		}

		// commands.go ReloadServers: a changed server is restarted and its
		// down state cleared.
		in.Port = good.Port()
		if _, err := env.st.UpdateServer(t.Context(), sv.ID, in); err != nil {
			t.Fatalf("store.UpdateServer: %v", err)
		}
		e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
		job = env.waitCompleted(t, r, added.ID)
		env.assertFile(t, added.ID, a)
		if job.MissingArticles != 0 {
			t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
		}
		if st := r.eng.Status(); e2eHasWarning(st, engine.WarnServerUnreachable, sv.ID) {
			t.Errorf("Status().Warnings = %+v still reports the fixed server as unreachable", st.Warnings)
		}
	})
}

// e2eLackOne starts a plain primary that holds every article of f except
// segment gone, and stores it with priority 0.
func e2eLackOne(t *testing.T, env *e2eEnv, f e2eFile, gone int) *nntptest.Server {
	t.Helper()
	primary := nntptest.Start(t, nntptest.Config{})
	for i, art := range f.Post.Articles {
		if i != gone {
			primary.AddArticle(art.MessageID, art.Body)
		}
	}
	env.addServer(t, primary, "Primary", 0, 2)
	return primary
}

// doc.go "Failover" (server states as decided for M2): an unreachable
// server stays a candidate, so segments wait for it; a failed (login
// rejected), disabled or removed server is not a candidate, and segments
// waiting for it become missing at that moment.
func TestE2EServerStates(t *testing.T) {
	const gone = 2

	t.Run("unreachable backup keeps the segment waiting until it is repointed", func(t *testing.T) {
		if testing.Short() {
			t.Skip("waits for the unreachable state")
		}
		env := e2eNewEnv(t)
		a := e2eNewFile("data.bin", 100_000, 10_000, 45)
		primary := e2eLackOne(t, env, a, gone)
		good := e2eFakeServer(t, nntptest.Config{}, a)
		in := store.ServerInput{
			Name: "Backup", Host: "127.0.0.1", Port: e2eClosedPort(t),
			Connections: 2, Priority: 1, Enabled: true,
		}
		bv := env.addServerInput(t, in)

		r := env.start(t)
		added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "waiting", a)})
		e2eWaitBodies(t, r, primary, a.segments())
		e2eWait(t, r, 15*time.Second, "a server-unreachable warning for the backup", func() (bool, string) {
			st := r.eng.Status()
			return e2eHasWarning(st, engine.WarnServerUnreachable, bv.ID), fmt.Sprintf("warnings %+v", st.Warnings)
		})
		time.Sleep(500 * time.Millisecond)
		job := env.job(t, added.ID)
		if e2eTerminal(job.State) || job.MissingArticles != 0 {
			t.Fatalf("job state %q with %d missing articles while the backup is unreachable, want it waiting with 0 missing",
				job.State, job.MissingArticles)
		}

		in.Port = good.Port()
		if _, err := env.st.UpdateServer(t.Context(), bv.ID, in); err != nil {
			t.Fatalf("store.UpdateServer: %v", err)
		}
		e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
		job = env.waitCompleted(t, r, added.ID)
		env.assertFile(t, added.ID, a)
		if job.MissingArticles != 0 {
			t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
		}
		if got := e2eBodies(good); got != 1 {
			t.Errorf("repointed backup received %d BODY commands, want 1 (the segment the primary lacked)", got)
		}
	})

	t.Run("unreachable backup removed: the waiting segment becomes missing", func(t *testing.T) {
		if testing.Short() {
			t.Skip("waits for the unreachable state")
		}
		env := e2eNewEnv(t)
		a := e2eNewFile("data.bin", 100_000, 10_000, 46)
		primary := e2eLackOne(t, env, a, gone)
		bv := env.addServerInput(t, store.ServerInput{
			Name: "Backup", Host: "127.0.0.1", Port: e2eClosedPort(t),
			Connections: 2, Priority: 1, Enabled: true,
		})

		r := env.start(t)
		added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "removed", a)})
		e2eWaitBodies(t, r, primary, a.segments())
		e2eWait(t, r, 15*time.Second, "a server-unreachable warning for the backup", func() (bool, string) {
			st := r.eng.Status()
			return e2eHasWarning(st, engine.WarnServerUnreachable, bv.ID), fmt.Sprintf("warnings %+v", st.Warnings)
		})
		if j := env.job(t, added.ID); e2eTerminal(j.State) {
			t.Fatalf("job ended %q while the backup was only unreachable", j.State)
		}

		if err := env.st.DeleteServer(t.Context(), bv.ID); err != nil {
			t.Fatalf("store.DeleteServer: %v", err)
		}
		e2eMust(t, r, "ReloadServers", func() error { return r.eng.ReloadServers(t.Context()) })
		job := env.waitState(t, r, added.ID, store.StateFailed, 10*time.Second)
		if job.MissingArticles != 1 {
			t.Errorf("MissingArticles = %d, want 1", job.MissingArticles)
		}
	})

	notCandidates := []struct {
		name string
		// add stores the backup, which holds every article.
		add func(t *testing.T, env *e2eEnv, backup *nntptest.Server) store.Server
		// tls makes the backup a TLS fake with a login.
		tls      bool
		wantWarn engine.WarningKind
	}{
		{
			name: "backup rejects the login",
			tls:  true,
			add: func(t *testing.T, env *e2eEnv, backup *nntptest.Server) store.Server {
				sv, _ := env.addTLSServer(t, backup, "Backup", 1, 2, "user", "wrong")
				return sv
			},
			wantWarn: engine.WarnServerLoginFailed,
		},
		{
			name: "backup disabled",
			add: func(t *testing.T, env *e2eEnv, backup *nntptest.Server) store.Server {
				return env.addServerInput(t, store.ServerInput{
					Name: "Backup", Host: backup.Host(), Port: backup.Port(),
					Connections: 2, Priority: 1, Enabled: false,
				})
			},
		},
	}
	for _, tc := range notCandidates {
		t.Run(tc.name+": the segment becomes missing", func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("data.bin", 100_000, 10_000, 47)
			e2eLackOne(t, env, a, gone)
			cfg := nntptest.Config{}
			if tc.tls {
				cfg = nntptest.Config{TLS: true, Username: "user", Password: "right"}
			}
			backup := e2eFakeServer(t, cfg, a)
			bv := tc.add(t, env, backup)

			r := env.start(t)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "missing", a)})
			// doc.go "End of a download": no par2 index, so failed.
			job := env.waitState(t, r, added.ID, store.StateFailed, e2eWaitTimeout)
			if job.MissingArticles != 1 {
				t.Errorf("MissingArticles = %d, want 1", job.MissingArticles)
			}
			if got := e2eBodies(backup); got != 0 {
				t.Errorf("backup answered %d BODY commands, want 0", got)
			}
			if tc.wantWarn != "" {
				if st := r.eng.Status(); !e2eHasWarning(st, tc.wantWarn, bv.ID) {
					t.Errorf("Status().Warnings = %+v, want %q for the backup", st.Warnings, tc.wantWarn)
				}
			}
		})
	}
}

// e2eBreakCRC replaces the pcrc32 value of a yEnc body with a wrong one.
func e2eBreakCRC(t *testing.T, body []byte) []byte {
	t.Helper()
	const key = "pcrc32="
	i := bytes.LastIndex(body, []byte(key))
	if i < 0 || i+len(key)+8 > len(body) {
		t.Fatalf("no pcrc32 in body")
	}
	out := bytes.Clone(body)
	v := out[i+len(key) : i+len(key)+8]
	for j := range v {
		if v[j] == '0' {
			v[j] = '1'
		} else {
			v[j] = '0'
		}
	}
	return out
}

// e2eDropTrailer removes the =yend line of a yEnc body.
func e2eDropTrailer(t *testing.T, body []byte) []byte {
	t.Helper()
	i := bytes.LastIndex(body, []byte("=yend"))
	if i < 0 {
		t.Fatalf("no =yend in body")
	}
	return bytes.Clone(body[:i])
}

// yenc.md "Validation": a part with a wrong CRC or without =yend is
// damaged but still written; worker.go classifyPart. doc.go "Failover": a
// body that is not usable yEnc counts like a 430.
func TestE2EDamagedArticles(t *testing.T) {
	const bad = 2
	tests := []struct {
		name string
		// mutate returns the body the primary serves for segment bad.
		mutate func(t *testing.T, body []byte) []byte
		backup bool
		// wantBackupBodies is the BODY count on the backup.
		wantBackupBodies int
	}{
		{
			// The data is intact, only pcrc32 is wrong: the written file
			// matches, which proves the damaged part was written.
			name:   "crc mismatch on the only server is written",
			mutate: e2eBreakCRC,
		},
		{
			// yenc.md: "If =yend is missing, the article was truncated.
			// Treat it as damaged." The data lines are complete.
			name:   "missing trailer on the only server is written",
			mutate: e2eDropTrailer,
		},
		{
			name:             "garbage on the primary, good copy on the backup",
			mutate:           func(*testing.T, []byte) []byte { return []byte("this is not yEnc\r\njust text\r\n") },
			backup:           true,
			wantBackupBodies: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			a := e2eNewFile("data.bin", 100_000, 10_000, 51)
			primary := e2eFakeServer(t, nntptest.Config{}, a)
			art := a.article(bad)
			primary.AddArticle(art.MessageID, tc.mutate(t, art.Body))
			env.addServer(t, primary, "Primary", 0, 2)
			var backup *nntptest.Server
			if tc.backup {
				backup = e2eFakeServer(t, nntptest.Config{}, a)
				env.addServer(t, backup, "Backup", 1, 2)
			}

			r := env.start(t)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "damaged", a)})
			job := env.waitCompleted(t, r, added.ID)

			env.assertFile(t, added.ID, a)
			if job.MissingArticles != 0 {
				t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
			}
			if got := e2eBodies(primary); got != a.segments() {
				t.Errorf("primary received %d BODY commands, want %d", got, a.segments())
			}
			if backup != nil {
				if got := e2eBodies(backup); got != tc.wantBackupBodies {
					t.Errorf("backup received %d BODY commands, want %d", got, tc.wantBackupBodies)
				}
			}
		})
	}
}

// ROADMAP M2 "Done when": the speed limit is respected within a
// tolerance. limiter.go: a token bucket with a burst of one second's
// worth; workers reserve the NZB segment size before each fetch.
func TestE2ESpeedLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 8 s")
	}

	t.Run("limit stored before Run", func(t *testing.T) {
		env := e2eNewEnv(t)
		const limit = 1 << 20 // 1 MiB/s
		a := e2eNewFile("big.bin", 5<<20, 256<<10, 61)
		srv := e2eFakeServer(t, nntptest.Config{}, a)
		env.addServer(t, srv, "Primary", 0, 4)
		if err := env.st.SetSpeedLimit(t.Context(), limit); err != nil {
			t.Fatalf("store.SetSpeedLimit: %v", err)
		}

		r := env.start(t)
		// Run loads the stored limit.
		e2eWait(t, r, 5*time.Second, "Status().SpeedLimit to show the stored limit", func() (bool, string) {
			got := r.eng.Status().SpeedLimit
			return got == limit, fmt.Sprintf("SpeedLimit %d", got)
		})
		start := time.Now()
		added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "limited", a)})
		env.waitCompleted(t, r, added.ID)
		elapsed := time.Since(start)
		env.assertFile(t, added.ID, a)

		// The bucket may start full (one second's worth of burst) or
		// empty; allow both, plus scheduling slack.
		encoded := float64(a.nzbBytes())
		lower := time.Duration((encoded-limit)/limit*float64(time.Second)) - 250*time.Millisecond
		upper := time.Duration(encoded/limit*float64(time.Second)) + 1250*time.Millisecond
		if elapsed < lower || elapsed > upper {
			t.Errorf("download of %.0f encoded bytes at %d B/s took %v, want between %v and %v", encoded, limit, elapsed, lower, upper)
		}
	})

	t.Run("limit changed at runtime", func(t *testing.T) {
		env := e2eNewEnv(t)
		const limit = 200 << 10 // 200 KiB/s
		a := e2eNewFile("big.bin", 5<<20, 64<<10, 62)
		srv := e2eFakeServer(t, nntptest.Config{}, a)
		env.addServer(t, srv, "Primary", 0, 4)

		r := env.start(t)
		e2eMust(t, r, "SetSpeedLimit", func() error { return r.eng.SetSpeedLimit(t.Context(), limit) })
		// commands.go SetSpeedLimit stores and applies the limit.
		if got, err := env.st.SpeedLimit(t.Context()); err != nil || got != limit {
			t.Errorf("store.SpeedLimit = %d, %v; want %d", got, err, limit)
		}
		if got := r.eng.Status().SpeedLimit; got != limit {
			t.Errorf("Status().SpeedLimit = %d, want %d", got, limit)
		}

		start := time.Now()
		added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "limited", a)})
		time.Sleep(1500 * time.Millisecond)
		bodies := e2eBodies(srv)
		elapsed := time.Since(start).Seconds()
		seg := float64(a.nzbBytes()) / float64(a.segments())
		// At most one burst plus rate × elapsed was reserved, plus slack
		// for one segment.
		maxBodies := int((elapsed+1)*limit/seg) + 1
		if bodies > maxBodies {
			t.Errorf("%d segments fetched in %.2f s at %d B/s, want at most %d", bodies, elapsed, limit, maxBodies)
		}
		if bodies >= a.segments() {
			t.Fatalf("all %d segments fetched before the limit was lifted", a.segments())
		}

		e2eMust(t, r, "SetSpeedLimit(0)", func() error { return r.eng.SetSpeedLimit(t.Context(), 0) })
		lifted := time.Now()
		env.waitState(t, r, added.ID, store.StateCompleted, 10*time.Second)
		// Waiters are woken at once: the remaining ~4.7 MB arrive from a
		// local server in well under 2 s.
		if d := time.Since(lifted); d > 2*time.Second {
			t.Errorf("the rest took %v after the limit was removed, want under 2 s", d)
		}
		env.assertFile(t, added.ID, a)
		if got, err := env.st.SpeedLimit(t.Context()); err != nil || got != 0 {
			t.Errorf("store.SpeedLimit = %d, %v; want 0", got, err)
		}
		if got := r.eng.Status().SpeedLimit; got != 0 {
			t.Errorf("Status().SpeedLimit = %d, want 0", got)
		}
	})
}

// CLAUDE.md "Smart par2" and commands.go AddNZB / ReleaseRecovery: par2
// recovery volumes are held back when the job has a par2 index file and
// released on demand, the smallest block total >= need, fewer files on a
// tie, all of them when they are not enough.
func TestE2ESmartPar2(t *testing.T) {
	const partSize = 8_000
	newJobFiles := func(vols ...string) (data, index e2eFile, volumes []e2eFile) {
		data = e2eNewFile("data.bin", 320_000, partSize, 71)
		index = e2eNewFile("data.par2", 3_000, partSize, 72)
		for i, v := range vols {
			volumes = append(volumes, e2eNewFile(v, 20_000, partSize, uint64(80+i)))
		}
		return data, index, volumes
	}
	fileView := func(d engine.JobDetailView, name string) (engine.FileView, bool) {
		for _, f := range d.Files {
			if f.Name == name {
				return f, true
			}
		}
		return engine.FileView{}, false
	}

	t.Run("volumes are held back", func(t *testing.T) {
		env := e2eNewEnv(t)
		data, index, vols := newJobFiles("data.vol00+01.par2", "data.vol01+02.par2", "data.vol03+04.par2")
		all := append([]e2eFile{data, index}, vols...)
		srv := e2eFakeServer(t, nntptest.Config{}, all...)
		env.addServer(t, srv, "Primary", 0, 2)

		r := env.start(t)
		added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "par2", all...)})
		job := env.waitCompleted(t, r, added.ID)

		env.assertFile(t, added.ID, data)
		env.assertFile(t, added.ID, index)
		for _, v := range vols {
			env.assertAbsent(t, added.ID, v.Name)
		}
		if got, want := e2eBodies(srv), e2eSegments(data, index); got != want {
			t.Errorf("server received %d BODY commands, want %d (data and index only)", got, want)
		}
		if job.MissingArticles != 0 {
			t.Errorf("MissingArticles = %d, want 0", job.MissingArticles)
		}
		// store.CreateJob: TotalArticles counts held-back files too.
		if job.TotalArticles != e2eSegments(all...) {
			t.Errorf("TotalArticles = %d, want %d", job.TotalArticles, e2eSegments(all...))
		}
		d := e2eDetail(t, r, added.ID)
		if len(d.Files) != len(all) {
			t.Fatalf("detail has %d files, want %d", len(d.Files), len(all))
		}
		wantKind := map[string]string{data.Name: "other", index.Name: "par2-index"}
		for _, v := range vols {
			wantKind[v.Name] = "par2-volume"
		}
		for i, f := range all {
			got := d.Files[i]
			held := wantKind[f.Name] == "par2-volume"
			if got.Name != f.Name || got.Kind != wantKind[f.Name] || got.HeldBack != held {
				t.Errorf("file %d = %+v, want name %q kind %q held back %v", i, got, f.Name, wantKind[f.Name], held)
			}
		}
	})

	t.Run("volumes without an index are not held back", func(t *testing.T) {
		env := e2eNewEnv(t)
		data, _, vols := newJobFiles("data.vol00+01.par2", "data.vol01+02.par2")
		all := append([]e2eFile{data}, vols...)
		srv := e2eFakeServer(t, nntptest.Config{}, all...)
		env.addServer(t, srv, "Primary", 0, 2)

		r := env.start(t)
		added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "noindex", all...)})
		env.waitCompleted(t, r, added.ID)
		for _, f := range all {
			env.assertFile(t, added.ID, f)
		}
		d := e2eDetail(t, r, added.ID)
		for _, f := range d.Files {
			if f.HeldBack {
				t.Errorf("file %s is held back in a job without a par2 index", f.Name)
			}
		}
	})

	releases := []struct {
		name     string
		vols     []string
		need     int
		want     int
		released []int // indexes into vols
	}{
		{
			name: "smallest total",
			vols: []string{"data.vol00+01.par2", "data.vol01+02.par2", "data.vol03+04.par2"},
			need: 3, want: 3, released: []int{0, 1},
		},
		{
			name: "fewer files on a tie",
			vols: []string{"data.vol00+01.par2", "data.vol01+02.par2", "data.vol03+03.par2"},
			need: 3, want: 3, released: []int{2},
		},
		{
			name: "one larger volume beats a larger total",
			vols: []string{"data.vol00+01.par2", "data.vol01+02.par2", "data.vol03+04.par2"},
			need: 4, want: 4, released: []int{2},
		},
		{
			name: "not enough releases all",
			vols: []string{"data.vol00+01.par2", "data.vol01+02.par2", "data.vol03+04.par2"},
			need: 100, want: 7, released: []int{0, 1, 2},
		},
	}
	for _, tc := range releases {
		t.Run("release "+tc.name, func(t *testing.T) {
			env := e2eNewEnv(t)
			data, index, vols := newJobFiles(tc.vols...)
			all := append([]e2eFile{data, index}, vols...)
			// One slow connection keeps the job downloading long enough
			// to release volumes before the data is done.
			srv := e2eFakeServer(t, nntptest.Config{Delay: 20 * time.Millisecond}, all...)
			env.addServer(t, srv, "Primary", 0, 1)

			r := env.start(t)
			added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "release", all...)})
			env.waitState(t, r, added.ID, store.StateDownloading, e2eWaitTimeout)
			var got int
			e2eMust(t, r, "ReleaseRecovery", func() error {
				var err error
				got, err = r.eng.ReleaseRecovery(t.Context(), added.ID, tc.need)
				return err
			})
			if got != tc.want {
				t.Errorf("ReleaseRecovery(%d) = %d, want %d", tc.need, got, tc.want)
			}
			env.waitCompleted(t, r, added.ID)

			want := e2eSegments(data, index)
			released := map[int]bool{}
			for _, i := range tc.released {
				released[i] = true
				want += vols[i].segments()
			}
			for i, v := range vols {
				if released[i] {
					env.assertFile(t, added.ID, v)
				} else {
					env.assertAbsent(t, added.ID, v.Name)
				}
			}
			if gotBodies := e2eBodies(srv); gotBodies != want {
				t.Errorf("server received %d BODY commands, want %d", gotBodies, want)
			}
			d := e2eDetail(t, r, added.ID)
			for i, v := range vols {
				f, ok := fileView(d, v.Name)
				if !ok {
					t.Errorf("detail lacks %s", v.Name)
					continue
				}
				if f.HeldBack == released[i] {
					t.Errorf("%s HeldBack = %v, want %v", v.Name, f.HeldBack, !released[i])
				}
			}
		})
	}

	t.Run("nothing held back returns 0", func(t *testing.T) {
		env := e2eNewEnv(t)
		data, index, _ := newJobFiles()
		r := env.start(t)
		added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "noheld", data, index), Paused: true})
		var got int
		e2eMust(t, r, "ReleaseRecovery", func() error {
			var err error
			got, err = r.eng.ReleaseRecovery(t.Context(), added.ID, 5)
			return err
		})
		if got != 0 {
			t.Errorf("ReleaseRecovery with nothing held back = %d, want 0", got)
		}
	})
}

// doc.go "Ownership": Run returns only after all of its goroutines have
// stopped. events.go Subscribe: subscriptions end when Run returns.
//
// Approach: after Run returned, the stacks of all goroutines are searched
// for frames of package engine or package nntp (pools and connections are
// owned by Run). The search is retried for a short settle time because the
// runtime may need a moment to retire exiting goroutines.
func TestE2EShutdownLeavesNothingRunning(t *testing.T) {
	if before := e2eEngineGoroutines(); len(before) > 0 {
		t.Fatalf("engine goroutines left over from an earlier test:\n%s", before[0])
	}
	env := e2eNewEnv(t)
	env.enableWatch(t)
	small := e2eNewFile("small.bin", 30_000, 10_000, 91)
	big := e2eNewFile("big.bin", 400_000, 4_000, 92)
	srv := e2eFakeServer(t, nntptest.Config{Delay: 20 * time.Millisecond}, small, big)
	env.addServer(t, srv, "Primary", 0, 3)

	r := env.start(t)
	collected := e2eSubscribe(t, r.eng, nil)
	raw, unsubRaw := r.eng.Subscribe()
	defer unsubRaw()

	first := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "small", small)})
	second := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "big", big)})
	env.waitCompleted(t, r, first.ID)
	e2eWaitBodies(t, r, srv, small.segments()+10)
	if env.job(t, second.ID).State == store.StateCompleted {
		t.Fatal("second job finished before the stop; the test needs fetches in flight")
	}

	r.stop(t)

	select {
	case <-collected.done:
	case <-time.After(2 * time.Second):
		t.Error("subscription channel still open 2 s after Run returned")
	}
	drained := time.After(2 * time.Second)
	for open := true; open; {
		select {
		case _, ok := <-raw:
			open = ok
		case <-drained:
			t.Fatal("unread subscription channel still open 2 s after Run returned")
		}
	}

	var left []string
	deadline := time.Now().Add(5 * time.Second)
	for {
		left = e2eEngineGoroutines()
		if len(left) == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(left) > 0 {
		t.Errorf("%d engine or nntp goroutines still running after Run returned; first:\n%s", len(left), left[0])
	}

	// The store holds a consistent resume state for the unfinished job.
	job := env.job(t, second.ID)
	if e2eTerminal(job.State) {
		t.Errorf("unfinished job is %q after shutdown", job.State)
	}
	if done := env.doneBits(t, second.ID); done > big.segments() {
		t.Errorf("%d done bits for %d segments", done, big.segments())
	}
}
