package engine

// White-box test of the statistics of a failed job (M13): failJob saves
// the job's unsaved usage before FinishJobWithDamage writes its job_stats
// row, so job_stats.downloaded_bytes is the job_servers sum and not short
// by the usage since the last checkpoint.

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// fsJobBytes returns job_stats.downloaded_bytes and the job_servers sum of
// a job. It reads through a second connection to the engine's database.
func fsJobBytes(t *testing.T, e *Engine, id string) (stats, servers int64) {
	t.Helper()
	path := filepath.Join(filepath.Dir(e.deps.DataDir), "downstream.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.QueryRowContext(t.Context(),
		"SELECT downloaded_bytes FROM job_stats WHERE job_id = ?", id).Scan(&stats); err != nil {
		t.Fatalf("read job_stats of %s: %v", id, err)
	}
	if err := db.QueryRowContext(t.Context(),
		"SELECT COALESCE(SUM(bytes), 0) FROM job_servers WHERE job_id = ?", id).Scan(&servers); err != nil {
		t.Fatalf("read job_servers of %s: %v", id, err)
	}
	return stats, servers
}

func TestFailedJobStatsCountUnsavedUsage(t *testing.T) {
	e, _ := unitEngineWith(t, time.Hour) // the flusher never ticks
	j, tasks := unitTasks(t, e, twoFileNZB, 2)
	ctx := t.Context()
	id := j.rec.ID

	// a is delivered and saved by the checkpoint of its fileDone.
	unitDeliver(t, e, tasks[0], dataA)
	// b is delivered and booked after that checkpoint: its usage is unsaved.
	lb, _ := frBook(t, e, tasks[1], dataB)
	lb.release()

	e.failJob(ctx, j, "A test fails the job.")
	// Every later checkpoint has run: usage that left with the job is saved.
	if err := e.checkpoint(ctx); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}

	stats, servers := fsJobBytes(t, e, id)
	want := int64(len(dataA) + len(dataB))
	if servers != want {
		t.Errorf("job_servers sum = %d, want %d (each delivery booked once)", servers, want)
	}
	if stats != servers {
		t.Errorf("job_stats.downloaded_bytes = %d, want the job_servers sum %d", stats, servers)
	}
}
