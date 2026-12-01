package engine_test

// End-to-end tests of the statistics the engine books (M13 T3): the
// articles a server did not have (NNTP 430) are counted per server and day
// in server_usage.missing, through the same checkpoint as the usage
// (store.ServerUsage.Missing, ROADMAP M13 "Decisions").

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"downstream/internal/engine"
	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// statsMissing returns the sum of server_usage.missing of a server over all
// days. It reads through a second connection, so the test does not depend
// on the store's statistics reads.
func (env *e2eEnv) statsMissing(t *testing.T, serverID string) int64 {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+e2eDBPath(env.root)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = db.Close() }()
	var n int64
	err = db.QueryRowContext(context.Background(),
		"SELECT COALESCE(SUM(missing), 0) FROM server_usage WHERE server_id = ?", serverID).Scan(&n)
	if err != nil {
		t.Fatalf("read server_usage.missing of %s: %v", serverID, err)
	}
	return n
}

// statsWaitMissing waits until the server's missing count equals want.
func (env *e2eEnv) statsWaitMissing(t *testing.T, r *e2eRun, name, serverID string, want int64) {
	t.Helper()
	e2eWait(t, r, e2eWaitTimeout, fmt.Sprintf("server_usage.missing of %s to be %d", name, want), func() (bool, string) {
		got := env.statsMissing(t, serverID)
		return got == want, fmt.Sprintf("missing = %d", got)
	})
}

// ROADMAP M13 "Done when": a segment missing on the primary and found on
// the backup counts one missing for the primary and none for the backup.
// The count is a delta per checkpoint, so a second job adds to it instead
// of replacing it, and a graceful stop must not book anything twice.
func TestE2EStatsMissingFoundOnBackup(t *testing.T) {
	env := e2eNewEnv(t)
	first := e2eNewFile("first.bin", 40_000, 4_000, 1301)   // 10 articles
	second := e2eNewFile("second.bin", 40_000, 4_000, 1302) // 10 articles
	// The primary lacks article 3 of the first file and articles 0 and 9
	// of the second; the backup has everything.
	primary := nntptest.Start(t, nntptest.Config{})
	for i, a := range first.Post.Articles {
		if i != 3 {
			primary.AddArticle(a.MessageID, a.Body)
		}
	}
	for i, a := range second.Post.Articles {
		if i != 0 && i != 9 {
			primary.AddArticle(a.MessageID, a.Body)
		}
	}
	backup := e2eFakeServer(t, nntptest.Config{}, first, second)

	ps := env.addServer(t, primary, "Primary", 0, 2)
	bs := env.addServer(t, backup, "Backup", 1, 2)
	r := env.start(t)

	a := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "first", first)})
	job := env.waitCompleted(t, r, a.ID)
	env.assertFile(t, a.ID, first)
	if job.MissingArticles != 0 {
		t.Errorf("first job MissingArticles = %d, want 0 (the backup had the article)", job.MissingArticles)
	}
	// ROADMAP M13 "Done when": one missing for the primary.
	env.statsWaitMissing(t, r, "Primary", ps.ID, 1)
	if got := e2eBodies(backup); got != 1 {
		t.Errorf("backup received %d BODY commands for the first job, want 1 (only the article the primary lacked)", got)
	}

	b := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "second", second)})
	env.waitCompleted(t, r, b.ID)
	env.assertFile(t, b.ID, second)
	// Added to the first job's count: 1 + 2.
	env.statsWaitMissing(t, r, "Primary", ps.ID, 3)

	r.stop(t)
	if got := env.statsMissing(t, ps.ID); got != 3 {
		t.Errorf("Primary missing after a graceful stop = %d, want 3 (nothing booked twice)", got)
	}
	// The backup had every article it was asked for.
	if got := env.statsMissing(t, bs.ID); got != 0 {
		t.Errorf("Backup missing = %d, want 0", got)
	}
}

// store.ServerUsage.Missing: "the number of articles this server did not
// have (NNTP 430)" and that were then asked of the next server or marked
// missing. An article that no server has counts one miss for each server
// that answered 430. A job that ends with a missing article and no par2
// goes through another finish path than a completed one (doc.go "End of a
// download"); its counts must be booked too (engine.go pendingUsage).
func TestE2EStatsMissingOnEveryServer(t *testing.T) {
	env := e2eNewEnv(t)
	f := e2eNewFile("lost.bin", 40_000, 4_000, 1303) // 10 articles
	// Article 2 is only on the backup, article 5 on neither server.
	primary := quotaServerWith(t, f, func(i int) bool { return i != 2 && i != 5 })
	backup := quotaServerWith(t, f, func(i int) bool { return i != 5 })

	ps := env.addServer(t, primary, "Primary", 0, 2)
	bs := env.addServer(t, backup, "Backup", 1, 2)
	r := env.start(t)

	added := e2eAdd(t, r.eng, engine.AddRequest{Data: e2eNZB(t, "lost", f)})
	job := env.waitState(t, r, added.ID, store.StateFailed, e2eWaitTimeout)
	if job.MissingArticles != 1 {
		t.Errorf("MissingArticles = %d, want 1 (article 5)", job.MissingArticles)
	}

	// Primary: 430 for articles 2 and 5. Backup: 430 for article 5 only.
	env.statsWaitMissing(t, r, "Primary", ps.ID, 2)
	env.statsWaitMissing(t, r, "Backup", bs.ID, 1)

	r.stop(t)
	if got := env.statsMissing(t, ps.ID); got != 2 {
		t.Errorf("Primary missing after a graceful stop = %d, want 2", got)
	}
	if got := env.statsMissing(t, bs.ID); got != 1 {
		t.Errorf("Backup missing after a graceful stop = %d, want 1", got)
	}
}
