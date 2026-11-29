package store_test

import (
	"path/filepath"
	"testing"
)

// 0004_pause_reason.sql adds jobs.pause_reason to an existing database
// (user_version 3) without touching its rows, and Queue and Job carry it.
// The version-3 file is made by dropping the column again, which leaves the
// schema exactly as 0001 to 0003 created it.
func TestMigration0004UpgradesExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3.db")
	st := openUnmanaged(t, path)
	job := createJob(t, st, "before.upgrade")
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	raw := openRaw(t, path)
	for _, q := range []string{
		"ALTER TABLE jobs DROP COLUMN pause_reason",
		"PRAGMA user_version = 3",
	} {
		if _, err := raw.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}

	st2 := openUnmanaged(t, path)
	t.Cleanup(func() {
		if err := st2.Close(); err != nil {
			t.Errorf("Close (after upgrade): %v", err)
		}
	})
	if v := userVersion(t, openRaw(t, path)); v != 4 {
		t.Errorf("user_version after upgrade = %d, want 4", v)
	}
	got, err := st2.Job(t.Context(), job.ID)
	if err != nil {
		t.Fatalf("Job after upgrade: %v", err)
	}
	if got.Name != job.Name || got.PauseReason != "" {
		t.Errorf("job after upgrade = name %q, pause reason %q; want %q and empty", got.Name, got.PauseReason, job.Name)
	}

	const reason = "The folder of this job was removed from the disk."
	if _, err := openRaw(t, path).ExecContext(t.Context(),
		"UPDATE jobs SET state = 'paused', pause_reason = ? WHERE id = ?", reason, job.ID); err != nil {
		t.Fatalf("set pause_reason: %v", err)
	}
	if got, err := st2.Job(t.Context(), job.ID); err != nil || got.PauseReason != reason {
		t.Errorf("Job PauseReason = %q (err %v), want %q", got.PauseReason, err, reason)
	}
	queue, err := st2.Queue(t.Context())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if len(queue) != 1 || queue[0].PauseReason != reason {
		t.Errorf("Queue = %+v, want one job with PauseReason %q", queue, reason)
	}
}
