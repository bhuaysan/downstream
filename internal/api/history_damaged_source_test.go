package api

// The damaged flag of a finished job has one source. The history.added
// event, GET /api/history, GET /api/jobs/{id} and POST
// /api/history/{id}/retry must agree on it, also when the job ended before
// any checkpoint saved its damaged counter (FlushInterval of an hour).

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"downstream/internal/nntp/nntptest"
	"downstream/internal/store"
)

// wantMsgDownloadDamaged is the docs/api.md "Errors" message of a download
// retry refused because of damaged articles.
const wantMsgDownloadDamaged = "Downloading again cannot help: some articles of this job arrived damaged and would fail again."

// docs/api.md "History": "`download` is left out when the job has damaged
// articles and failed before extracting ... A retry with a stage that is not
// listed is 409"; docs/api.md "Errors": "409 | Retry download of a job with
// damaged articles"; docs/api.md "Events": history.added carries a
// HistoryItem.
//
// data.bin has a damaged first segment (wrong pcrc32, yenc.md "Validation":
// written and counted as damaged) and a last segment that only a stalling
// backup has, so data.bin never completes and no end-of-file checkpoint
// saves its counter. blocked.bin, next in NZB order, cannot be created (a
// directory has its name), which fails the job in downloading (engine doc.go
// "End of a download") without any checkpoint in between. The primary has
// one connection, so its pipelined answers come in command order and the
// damaged segment is booked long before blocked.bin's first segment.
func TestDamagedFlagAgreesAcrossEventHistoryJobAndRetry(t *testing.T) {
	env := newEnvWith(t, envOpts{}, envWith{flush: time.Hour})

	data := newTestFile("data.bin", 32_000, 2_000, 981)
	blocked := newTestFile("blocked.bin", 4_000, 2_000, 982)
	last := data.segments() - 1

	primary := nntptest.Start(t, nntptest.Config{})
	for i, a := range data.Post.Articles {
		switch i {
		case 0:
			primary.AddArticle(a.MessageID, m5BreakCRC(t, a.Body))
		case last:
			// Only on the stalling backup.
		default:
			primary.AddArticle(a.MessageID, a.Body)
		}
	}
	primary.AddPost(blocked.Post)
	stall := nntptest.Start(t, nntptest.Config{})
	stall.AddArticle(data.Post.Articles[last].MessageID, data.Post.Articles[last].Body)
	stall.StallNext(1_000_000)
	env.storeServer(t, store.ServerInput{
		Name: "Primary", Host: primary.Host(), Port: primary.Port(), Connections: 1, Priority: 0, Enabled: true,
	})
	env.storeServer(t, store.ServerInput{
		Name: "Stalling", Host: stall.Host(), Port: stall.Port(), Connections: 1, Priority: 1, Enabled: true,
	})

	c := env.openSSE(t)
	id := env.addJob(t, "Damaged.Then.Blocked", buildNZB(t, "", data, blocked), true).ID
	if err := os.MkdirAll(filepath.Join(env.jobDir(t, id), blocked.Name), 0o750); err != nil {
		t.Fatalf("create the blocking directory: %v", err)
	}
	if err := env.eng.ResumeJob(t.Context(), id); err != nil {
		t.Fatalf("Engine.ResumeJob: %v", err)
	}

	ev := c.next(t, "history.added", waitTimeout, event("history.added", id)).object(t)
	if got := ev["status"]; got != "failed" {
		t.Fatalf("setup: history.added status = %v, want failed", got)
	}
	if got := ev["failedStage"]; got != "downloading" {
		t.Fatalf("setup: history.added failedStage = %v, want downloading", got)
	}
	evStages := m5Stages(t, "history.added", ev)
	if slices.Contains(evStages, "download") {
		t.Fatalf("setup: history.added retryStages = %v; the event does not count the job as damaged, so the damaged article was not delivered before the job failed", evStages)
	}
	if want := []string{}; !slices.Equal(evStages, want) {
		t.Errorf("history.added retryStages = %v, want %v (damaged, failed in downloading)", evStages, want)
	}

	env.waitInHistory(t, id)
	it := env.historyItem(t, id)
	if got := m5Stages(t, "GET /api/history item", it); !slices.Equal(got, evStages) {
		t.Errorf("GET /api/history retryStages = %v, but history.added said %v; they must agree", got, evStages)
	}
	d := env.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
	if got := m5Stages(t, "GET /api/jobs/{id}", d); !slices.Equal(got, evStages) {
		t.Errorf("GET /api/jobs/{id} retryStages = %v, but history.added said %v; they must agree", got, evStages)
	}

	historyBefore := env.historySnapshot(t)
	res := env.retry(t, id, map[string]string{"stage": "download"})
	if res.Status != http.StatusConflict {
		t.Fatalf("POST retry {stage: download} = %d %s, want 409 %q", res.Status, res.Body, wantMsgDownloadDamaged)
	}
	if msg := res.wantError(t, http.StatusConflict); msg != wantMsgDownloadDamaged {
		t.Errorf("retry error message = %q, want %q", msg, wantMsgDownloadDamaged)
	}
	if got := env.historySnapshot(t); got != historyBefore {
		t.Errorf("the history changed after a refused retry:\nbefore %s\nafter  %s", historyBefore, got)
	}
	if slices.Contains(env.queueIDs(t), id) {
		t.Error("the job is in the queue after a refused retry")
	}
}
