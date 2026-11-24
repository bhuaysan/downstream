package api

// POST /api/history/{id}/retry for a job whose stored NZB is damaged: the
// engine fails the retry with engine.ErrJobDamaged (wrapped with
// ErrInvalidState) and the handler answers 409 with its own message, not the
// generic one for a retry from the wrong step.

import (
	"context"
	"database/sql"
	"net/http"
	"path/filepath"
	"testing"

	"downstream/internal/store"
)

// wantMsgJobDamaged is the exact message the API answers when the stored job
// cannot be loaded.
const wantMsgJobDamaged = "The stored job is damaged and cannot be retried."

// corruptStoredNZB overwrites the stored NZB of a job through a second
// connection to the database file. The "sqlite" driver is registered by
// package store.
func (e *testEnv) corruptStoredNZB(t *testing.T, id string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(e.root, "downstream.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = db.Close() }()
	garbage := []byte{0x1f, 0x8b, 0x08, 0x00, 'g', 'a', 'r', 'b', 'a', 'g', 'e'}
	if _, err := db.ExecContext(context.Background(), `UPDATE jobs SET nzb = ? WHERE id = ?`, garbage, id); err != nil {
		t.Fatalf("corrupt the stored NZB: %v", err)
	}
}

// docs/api.md "History" (retry) and the engine's ErrJobDamaged: the retry of
// a job that cannot be loaded gives 409 with "The stored job is damaged and
// cannot be retried.", for every stage. The generic message stays for the
// other refusals (see TestRetryRefused).
func TestRetryDamagedJobIsConflictWithItsOwnMessage(t *testing.T) {
	tests := []struct {
		name   string
		failed store.JobState
		body   any
	}{
		{name: "download", failed: store.StateVerifying, body: map[string]string{"stage": "download"}},
		{name: "no body", failed: store.StateRepairing, body: nil},
		{name: "repair", failed: store.StateRepairing, body: map[string]string{"stage": "repair"}},
		{name: "extract", failed: store.StateExtracting, body: map[string]string{"stage": "extract"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			post := newFakePost(map[string]store.JobState{"Damaged": tt.failed}, 0)
			h := newRetryHarness(t, post, "Damaged")
			env := h.env
			id := h.failedJob(t, "Damaged")
			env.corruptStoredNZB(t, id)

			res := env.retry(t, id, tt.body)
			msg := res.wantError(t, http.StatusConflict)
			if msg != wantMsgJobDamaged {
				t.Errorf("error message = %q, want %q", msg, wantMsgJobDamaged)
			}
			if msg == msgCannotRetry {
				t.Error("the generic msgCannotRetry was used for a damaged job")
			}
			// The job stays in the history as failed, and is not queued.
			if it := env.historyItem(t, id); it == nil || it["status"] != "failed" {
				t.Errorf("history item after the refused retry = %v, want status failed", it)
			}
			for _, q := range env.queueIDs(t) {
				if q == id {
					t.Error("the damaged job is in the queue after the refused retry")
				}
			}
			if got := post.totalCalls(); got != 1 {
				t.Errorf("post-processing was called %d times, want 1", got)
			}
		})
	}
}
