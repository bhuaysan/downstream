package store_test

import (
	"context"
	"database/sql"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"downstream/internal/store"
)

// usageRow is one row of the server_usage table.
type usageRow struct {
	Day      string
	Articles int
	Bytes    int64
}

// rawUsageRows returns the server_usage rows of a server ordered by day.
func rawUsageRows(t *testing.T, db *sql.DB, serverID string) []usageRow {
	t.Helper()
	rows, err := db.QueryContext(t.Context(),
		"SELECT day, articles, bytes FROM server_usage WHERE server_id = ? ORDER BY day", serverID)
	if err != nil {
		t.Fatalf("query server_usage: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []usageRow
	for rows.Next() {
		var r usageRow
		if err := rows.Scan(&r.Day, &r.Articles, &r.Bytes); err != nil {
			t.Fatalf("scan server_usage: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("server_usage rows: %v", err)
	}
	return out
}

// wantUsageRows fails the test unless the server's server_usage rows are
// exactly want, ordered by day.
func wantUsageRows(t *testing.T, db *sql.DB, serverID string, want ...usageRow) {
	t.Helper()
	if got := rawUsageRows(t, db, serverID); !slices.Equal(got, want) {
		t.Errorf("server_usage rows of %s = %+v, want %+v", serverID, got, want)
	}
}

// createQuotaServer creates a server with the given block size and used
// amount.
func createQuotaServer(t *testing.T, st *store.Store, quota, used int64) store.Server {
	t.Helper()
	in := baseServerInput()
	in.QuotaBytes, in.QuotaUsedBytes = &quota, &used
	srv, err := st.CreateServer(t.Context(), in)
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	return srv
}

// quotaUsed returns the stored QuotaUsedBytes of a server.
func quotaUsed(t *testing.T, st *store.Store, serverID string) int64 {
	t.Helper()
	srv, err := st.Server(t.Context(), serverID)
	if err != nil {
		t.Fatalf("Server(%s): %v", serverID, err)
	}
	return srv.QuotaUsedBytes
}

// at returns a local time on 2025-03 at the given day, hour and minute.
func at(day, hour, minute int) time.Time {
	return time.Date(2025, 3, day, hour, minute, 0, 0, time.Local)
}

// docs/block-accounts.md "Where usage is booked" 2 and "Day key": the delta
// of a checkpoint goes to the row of the local day of Progress.At; the same
// day adds up in one row, a new day makes a new row, servers are separate.
func TestSaveProgressBooksServerUsagePerLocalDay(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	a := createQuotaServer(t, st, 0, 0)
	b := createQuotaServer(t, st, 0, 0)
	job := createJob(t, st, "days")
	other := createJob(t, st, "days.other")

	checkpoints := []store.Progress{
		{At: at(1, 12, 0), Servers: []store.ServerUsage{{JobID: job.ID, ServerID: a.ID, Articles: 2, Bytes: 100}}},
		// Same local day, late evening: adds to the same row. Evening and
		// early morning are used so that the UTC date differs from the local
		// one in most time zones.
		{At: at(1, 23, 30), Servers: []store.ServerUsage{
			{JobID: job.ID, ServerID: a.ID, Articles: 1, Bytes: 50},
			{JobID: job.ID, ServerID: b.ID, Articles: 1, Bytes: 7},
		}},
		// Next local day: a new row.
		{At: at(2, 0, 30), Servers: []store.ServerUsage{{JobID: job.ID, ServerID: a.ID, Articles: 4, Bytes: 400}}},
		// Two jobs, same server, same checkpoint: one row, summed.
		{At: at(2, 9, 0), Servers: []store.ServerUsage{
			{JobID: job.ID, ServerID: a.ID, Articles: 1, Bytes: 1},
			{JobID: other.ID, ServerID: a.ID, Articles: 2, Bytes: 2},
		}},
		// A checkpoint of an earlier day written later still goes to its day.
		{At: at(1, 8, 0), Servers: []store.ServerUsage{{JobID: job.ID, ServerID: a.ID, Articles: 10, Bytes: 1000}}},
	}
	for i, p := range checkpoints {
		if err := st.SaveProgress(t.Context(), p); err != nil {
			t.Fatalf("checkpoint %d: SaveProgress: %v", i, err)
		}
	}

	wantUsageRows(t, raw, a.ID,
		usageRow{"2025-03-01", 13, 1150},
		usageRow{"2025-03-02", 7, 403},
	)
	wantUsageRows(t, raw, b.ID, usageRow{"2025-03-01", 1, 7})

	// job_servers is still booked per job as before.
	got, err := st.JobServers(t.Context(), job.ID)
	if err != nil {
		t.Fatalf("JobServers: %v", err)
	}
	want := []store.ServerUsage{
		{JobID: job.ID, ServerID: a.ID, Articles: 18, Bytes: 1551},
		{JobID: job.ID, ServerID: b.ID, Articles: 1, Bytes: 7},
	}
	slices.SortFunc(want, func(x, y store.ServerUsage) int { return strings.Compare(x.ServerID, y.ServerID) })
	if !slices.Equal(got, want) {
		t.Errorf("JobServers = %+v, want %+v", got, want)
	}
}

// progress.go: "Progress.At ... the zero time means now."
func TestSaveProgressZeroAtBooksToToday(t *testing.T) {
	st, path := openTestStorePath(t)
	srv := createQuotaServer(t, st, 0, 0)
	job := createJob(t, st, "now")

	before := time.Now()
	err := st.SaveProgress(t.Context(), store.Progress{
		Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 3, Bytes: 30}},
	})
	after := time.Now()
	if err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}

	rows := rawUsageRows(t, openRaw(t, path), srv.ID)
	if len(rows) != 1 {
		t.Fatalf("server_usage rows = %+v, want exactly one", rows)
	}
	// The clock may pass midnight during the call, so both days are valid.
	days := []string{before.In(time.Local).Format("2006-01-02"), after.In(time.Local).Format("2006-01-02")}
	if !slices.Contains(days, rows[0].Day) {
		t.Errorf("day = %q, want today in the local time zone (%v)", rows[0].Day, days)
	}
	if rows[0].Articles != 3 || rows[0].Bytes != 30 {
		t.Errorf("row = %+v, want 3 articles and 30 bytes", rows[0])
	}
}

// docs/block-accounts.md "Where usage is booked" 3: quota_used_bytes grows
// only while quota_bytes > 0, and server_usage is booked either way.
func TestSaveProgressAddsToQuotaUsedOnlyWithBlock(t *testing.T) {
	tests := []struct {
		name      string
		quota     int64
		used      int64
		bytes     []int64 // one delta per entry, all in one checkpoint
		wantUsed  int64
		wantUsage int64
	}{
		{"block adds the bytes", 1000, 100, []int64{50}, 150, 50},
		{"no block counts nothing", 0, 0, []int64{50}, 0, 50},
		{"no block keeps an entered amount", 0, 77, []int64{50}, 77, 50},
		{"several deltas add up", 1000, 0, []int64{10, 20, 30}, 60, 60},
		// docs/block-accounts.md "When a block is used up": workers in flight
		// overshoot, and the counter keeps counting past the block.
		{"counter goes past the block", 100, 90, []int64{30}, 120, 30},
		{"used already above the block keeps counting", 100, 150, []int64{5}, 155, 5},
		{"zero delta changes nothing", 1000, 100, []int64{0}, 100, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			srv := createQuotaServer(t, st, tt.quota, tt.used)
			job := createJob(t, st, "quota")
			var deltas []store.ServerUsage
			for _, b := range tt.bytes {
				deltas = append(deltas, store.ServerUsage{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: b})
			}
			if err := st.SaveProgress(t.Context(), store.Progress{At: at(1, 12, 0), Servers: deltas}); err != nil {
				t.Fatalf("SaveProgress: %v", err)
			}

			if got := quotaUsed(t, st, srv.ID); got != tt.wantUsed {
				t.Errorf("QuotaUsedBytes = %d, want %d", got, tt.wantUsed)
			}
			var total int64
			for _, r := range rawUsageRows(t, openRaw(t, path), srv.ID) {
				total += r.Bytes
			}
			if total != tt.wantUsage {
				t.Errorf("server_usage bytes = %d, want %d", total, tt.wantUsage)
			}
			if got, err := st.Server(t.Context(), srv.ID); err != nil || got.QuotaBytes != tt.quota {
				t.Errorf("QuotaBytes = %d (err %v), want %d unchanged", got.QuotaBytes, err, tt.quota)
			}
		})
	}
}

// docs/block-accounts.md "Where usage is booked" 3: "Without a block nothing
// is counted against one, so a block set later starts at what the owner
// enters."
func TestQuotaSetLaterStartsAtEnteredAmount(t *testing.T) {
	st := openTestStore(t)
	srv := createQuotaServer(t, st, 0, 0)
	job := createJob(t, st, "later")
	save := func(bytes int64) {
		t.Helper()
		err := st.SaveProgress(t.Context(), store.Progress{
			At: at(1, 12, 0), Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: bytes}},
		})
		if err != nil {
			t.Fatalf("SaveProgress: %v", err)
		}
	}

	save(500) // before the block exists
	up := baseServerInput()
	up.QuotaBytes = ptr(int64(1000))
	if _, err := st.UpdateServer(t.Context(), srv.ID, up); err != nil {
		t.Fatalf("UpdateServer: %v", err)
	}
	if got := quotaUsed(t, st, srv.ID); got != 0 {
		t.Fatalf("QuotaUsedBytes after setting a block = %d, want 0 (the 500 bytes before it do not count)", got)
	}
	save(20)
	if got := quotaUsed(t, st, srv.ID); got != 20 {
		t.Errorf("QuotaUsedBytes = %d, want 20", got)
	}
}

// docs/block-accounts.md "Where usage is booked" 2: "It is booked even when
// the job was deleted in the meantime: the bytes were downloaded." The
// job_servers row is skipped as before.
func TestSaveProgressBooksUsageOfDeletedJob(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	srv := createQuotaServer(t, st, 1000, 100)
	gone := createJob(t, st, "gone")
	live := createJob(t, st, "live")
	if err := st.DeleteJob(t.Context(), gone.ID); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}

	err := st.SaveProgress(t.Context(), store.Progress{
		At: at(1, 12, 0),
		Servers: []store.ServerUsage{
			{JobID: gone.ID, ServerID: srv.ID, Articles: 2, Bytes: 200},
			{JobID: "never-existed", ServerID: srv.ID, Articles: 1, Bytes: 10},
			{JobID: live.ID, ServerID: srv.ID, Articles: 4, Bytes: 40},
		},
	})
	if err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}

	wantUsageRows(t, raw, srv.ID, usageRow{"2025-03-01", 7, 250})
	if got := quotaUsed(t, st, srv.ID); got != 350 {
		t.Errorf("QuotaUsedBytes = %d, want 350 (100 + 200 + 10 + 40)", got)
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM job_servers WHERE job_id IN (?, ?)", gone.ID, "never-existed"); n != 0 {
		t.Errorf("job_servers has %d rows for deleted jobs, want 0", n)
	}
	got, err := st.JobServers(t.Context(), live.ID)
	if err != nil {
		t.Fatalf("JobServers: %v", err)
	}
	if want := []store.ServerUsage{{JobID: live.ID, ServerID: srv.ID, Articles: 4, Bytes: 40}}; !slices.Equal(got, want) {
		t.Errorf("JobServers(live) = %+v, want %+v", got, want)
	}
}

// docs/block-accounts.md "Where usage is booked" 2: "only while the server
// exists". A server id that does not exist is skipped without error.
func TestSaveProgressSkipsUnknownServer(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	srv := createQuotaServer(t, st, 1000, 0)
	job := createJob(t, st, "ghost")

	err := st.SaveProgress(t.Context(), store.Progress{
		At: at(1, 12, 0),
		Servers: []store.ServerUsage{
			{JobID: job.ID, ServerID: "ghost", Articles: 9, Bytes: 900},
			{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: 10},
		},
	})
	if err != nil {
		t.Fatalf("SaveProgress with an unknown server id: %v", err)
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM server_usage WHERE server_id = 'ghost'"); n != 0 {
		t.Errorf("server_usage has %d rows for an unknown server, want 0", n)
	}
	wantUsageRows(t, raw, srv.ID, usageRow{"2025-03-01", 1, 10})
	if got := quotaUsed(t, st, srv.ID); got != 10 {
		t.Errorf("QuotaUsedBytes = %d, want 10", got)
	}
	// job_servers has no foreign key on the server and is booked as before.
	got, err := st.JobServers(t.Context(), job.ID)
	if err != nil {
		t.Fatalf("JobServers: %v", err)
	}
	want := []store.ServerUsage{
		{JobID: job.ID, ServerID: "ghost", Articles: 9, Bytes: 900},
		{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: 10},
	}
	slices.SortFunc(want, func(x, y store.ServerUsage) int { return strings.Compare(x.ServerID, y.ServerID) })
	if !slices.Equal(got, want) {
		t.Errorf("JobServers = %+v, want %+v", got, want)
	}
}

// docs/block-accounts.md "Where usage is booked": all of it happens "in its
// one transaction". A write that fails inside SaveProgress leaves neither
// usage nor quota behind.
func TestSaveProgressUsageIsAllOrNothing(t *testing.T) {
	tests := []struct {
		name    string
		trigger string
	}{
		{
			"server_usage insert fails",
			`CREATE TRIGGER fail_usage BEFORE INSERT ON server_usage BEGIN SELECT RAISE(ABORT, 'forced failure'); END`,
		},
		{
			"quota update fails",
			`CREATE TRIGGER fail_quota BEFORE UPDATE OF quota_used_bytes ON servers BEGIN SELECT RAISE(ABORT, 'forced failure'); END`,
		},
		{
			"job_servers insert fails",
			`CREATE TRIGGER fail_job_servers BEFORE INSERT ON job_servers BEGIN SELECT RAISE(ABORT, 'forced failure'); END`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			raw := openRaw(t, path)
			srv := createQuotaServer(t, st, 1000, 100)
			j := createJob(t, st, "atomic")
			f := jobFiles(t, st, j.ID)[0]

			// Baseline checkpoint before the trigger exists.
			if err := st.SaveProgress(t.Context(), store.Progress{
				At:      at(1, 12, 0),
				Jobs:    []store.JobProgress{{JobID: j.ID, DoneBytes: 10}},
				Servers: []store.ServerUsage{{JobID: j.ID, ServerID: srv.ID, Articles: 1, Bytes: 10}},
			}); err != nil {
				t.Fatalf("baseline SaveProgress: %v", err)
			}
			rawExec(t, raw, tt.trigger)

			err := st.SaveProgress(t.Context(), store.Progress{
				At:      at(2, 12, 0), // a new day, so server_usage needs an insert
				Files:   []store.FileProgress{{FileID: f.ID, FileSize: 999, Done: bitmapOf(10, 0, 1), Missing: bitmapOf(10)}},
				Jobs:    []store.JobProgress{{JobID: j.ID, DoneBytes: 9999}},
				Servers: []store.ServerUsage{{JobID: j.ID, ServerID: srv.ID, Articles: 5, Bytes: 50}},
			})
			if err == nil {
				t.Fatal("SaveProgress succeeded although a write inside it failed")
			}

			wantUsageRows(t, raw, srv.ID, usageRow{"2025-03-01", 1, 10})
			if got := quotaUsed(t, st, srv.ID); got != 110 {
				t.Errorf("QuotaUsedBytes = %d, want the baseline 110", got)
			}
			if got := mustJob(t, st, j.ID); got.DoneBytes != 10 {
				t.Errorf("job DoneBytes = %d, want the baseline 10", got.DoneBytes)
			}
			usage, err := st.JobServers(t.Context(), j.ID)
			if err != nil {
				t.Fatalf("JobServers: %v", err)
			}
			if want := []store.ServerUsage{{JobID: j.ID, ServerID: srv.ID, Articles: 1, Bytes: 10}}; !slices.Equal(usage, want) {
				t.Errorf("JobServers = %+v, want only the baseline %+v", usage, want)
			}
		})
	}
}

func TestSaveProgressCancelledContextBooksNoUsage(t *testing.T) {
	st, path := openTestStorePath(t)
	srv := createQuotaServer(t, st, 1000, 100)
	job := createJob(t, st, "cancel.usage")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := st.SaveProgress(ctx, store.Progress{
		At:      at(1, 12, 0),
		Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: 10}},
	})
	if err == nil {
		t.Fatal("SaveProgress with a cancelled context succeeded, want an error")
	}
	if rows := rawUsageRows(t, openRaw(t, path), srv.ID); len(rows) != 0 {
		t.Errorf("server_usage rows = %+v, want none", rows)
	}
	if got := quotaUsed(t, st, srv.ID); got != 100 {
		t.Errorf("QuotaUsedBytes = %d, want 100 (unchanged)", got)
	}
}

// docs/block-accounts.md "Where usage is booked": ServerUsageTotals sums
// server_usage into today (the day key of now), this month (same YYYY-MM
// prefix) and the total. The rows are inserted raw so that the test does not
// depend on SaveProgress.
func TestServerUsageTotals(t *testing.T) {
	type row struct {
		day   string
		bytes int64
	}
	// Local midday on the given date; midday avoids DST and midnight edges.
	noon := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.Local) }

	march := []row{
		{"2025-03-15", 100},   // today
		{"2025-03-02", 10},    // earlier this month
		{"2025-03-20", 5},     // later this month
		{"2025-02-28", 1000},  // last month
		{"2024-03-15", 10000}, // same month and day, last year
		{"2025-04-01", 20000}, // next month
	}
	yearEnd := []row{
		{"2025-12-31", 1},
		{"2026-01-01", 2},
		{"2025-01-31", 4},
	}
	tests := []struct {
		name string
		rows []row
		now  time.Time
		want store.UsageTotals
	}{
		{"mid month", march, noon(2025, 3, 15), store.UsageTotals{TodayBytes: 100, MonthBytes: 115, TotalBytes: 31115}},
		// docs/block-accounts.md: month = days with the same YYYY-MM prefix,
		// so a later day of the month counts for the month but not for today.
		{"first row day", march, noon(2025, 3, 2), store.UsageTotals{TodayBytes: 10, MonthBytes: 115, TotalBytes: 31115}},
		{"day without rows", march, noon(2025, 3, 10), store.UsageTotals{TodayBytes: 0, MonthBytes: 115, TotalBytes: 31115}},
		{"month without rows", march, noon(2025, 5, 1), store.UsageTotals{TodayBytes: 0, MonthBytes: 0, TotalBytes: 31115}},
		{"last month only", march, noon(2025, 2, 28), store.UsageTotals{TodayBytes: 1000, MonthBytes: 1000, TotalBytes: 31115}},
		{"last year same month", march, noon(2024, 3, 15), store.UsageTotals{TodayBytes: 10000, MonthBytes: 10000, TotalBytes: 31115}},
		{"last day of year", yearEnd, noon(2025, 12, 31), store.UsageTotals{TodayBytes: 1, MonthBytes: 1, TotalBytes: 7}},
		{"first day of next year", yearEnd, noon(2026, 1, 1), store.UsageTotals{TodayBytes: 2, MonthBytes: 2, TotalBytes: 7}},
		// The day comes from now in the local zone, whatever location now
		// carries: the same instant in UTC must give the same answer.
		{"now given in UTC", march, noon(2025, 3, 15).UTC(), store.UsageTotals{TodayBytes: 100, MonthBytes: 115, TotalBytes: 31115}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			raw := openRaw(t, path)
			srv := createQuotaServer(t, st, 0, 0)
			for _, r := range tt.rows {
				rawExec(t, raw, "INSERT INTO server_usage (server_id, day, articles, bytes) VALUES (?, ?, 1, ?)",
					srv.ID, r.day, r.bytes)
			}

			got, err := st.ServerUsageTotals(t.Context(), tt.now)
			if err != nil {
				t.Fatalf("ServerUsageTotals: %v", err)
			}
			if len(got) != 1 {
				t.Fatalf("ServerUsageTotals has %d servers (%v), want 1", len(got), got)
			}
			if got[srv.ID] != tt.want {
				t.Errorf("ServerUsageTotals[%s] = %+v, want %+v", srv.ID, got[srv.ID], tt.want)
			}
		})
	}
}

// Servers are summed separately, and a server without rows is absent from
// the map (not present with zeros).
func TestServerUsageTotalsPerServer(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	a := createQuotaServer(t, st, 0, 0)
	b := createQuotaServer(t, st, 0, 0)
	none := createQuotaServer(t, st, 0, 0)
	ins := "INSERT INTO server_usage (server_id, day, articles, bytes) VALUES (?, ?, 1, ?)"
	rawExec(t, raw, ins, a.ID, "2025-03-15", 100)
	rawExec(t, raw, ins, a.ID, "2025-02-01", 1)
	rawExec(t, raw, ins, b.ID, "2025-03-14", 20)
	rawExec(t, raw, ins, b.ID, "2025-03-15", 3)

	got, err := st.ServerUsageTotals(t.Context(), time.Date(2025, 3, 15, 12, 0, 0, 0, time.Local))
	if err != nil {
		t.Fatalf("ServerUsageTotals: %v", err)
	}
	want := map[string]store.UsageTotals{
		a.ID: {TodayBytes: 100, MonthBytes: 100, TotalBytes: 101},
		b.ID: {TodayBytes: 3, MonthBytes: 23, TotalBytes: 23},
	}
	if !maps.Equal(got, want) {
		t.Errorf("ServerUsageTotals = %+v, want %+v", got, want)
	}
	if _, ok := got[none.ID]; ok {
		t.Errorf("server without rows is in the map: %+v", got[none.ID])
	}
}

func TestServerUsageTotalsNoRows(t *testing.T) {
	st := openTestStore(t)
	createQuotaServer(t, st, 0, 0)
	got, err := st.ServerUsageTotals(t.Context(), time.Date(2025, 3, 15, 12, 0, 0, 0, time.Local))
	if err != nil {
		t.Fatalf("ServerUsageTotals with no rows: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("ServerUsageTotals = %+v, want an empty map", got)
	}
}

// End to end through SaveProgress: what a checkpoint books is what
// ServerUsageTotals reports.
func TestServerUsageTotalsAfterSaveProgress(t *testing.T) {
	st := openTestStore(t)
	srv := createQuotaServer(t, st, 0, 0)
	job := createJob(t, st, "totals")
	for _, c := range []struct {
		at    time.Time
		bytes int64
	}{
		{time.Date(2025, 3, 15, 9, 0, 0, 0, time.Local), 100},
		{time.Date(2025, 3, 15, 15, 0, 0, 0, time.Local), 200},
		{time.Date(2025, 3, 3, 12, 0, 0, 0, time.Local), 30},
		{time.Date(2025, 1, 3, 12, 0, 0, 0, time.Local), 4},
	} {
		err := st.SaveProgress(t.Context(), store.Progress{
			At: c.at, Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: c.bytes}},
		})
		if err != nil {
			t.Fatalf("SaveProgress: %v", err)
		}
	}
	got, err := st.ServerUsageTotals(t.Context(), time.Date(2025, 3, 15, 12, 0, 0, 0, time.Local))
	if err != nil {
		t.Fatalf("ServerUsageTotals: %v", err)
	}
	want := store.UsageTotals{TodayBytes: 300, MonthBytes: 330, TotalBytes: 334}
	if got[srv.ID] != want {
		t.Errorf("ServerUsageTotals[%s] = %+v, want %+v", srv.ID, got[srv.ID], want)
	}
}

// docs/api.md: "Deleting jobs or history keeps it; deleting the server
// removes it." The usage of a deleted job stays in server_usage and in the
// quota counter.
func TestUsageSurvivesJobAndHistoryDeletes(t *testing.T) {
	tests := []struct {
		name   string
		finish bool
		del    func(*store.Store, context.Context, string) error
	}{
		{"DeleteJob of a queued job", false, func(st *store.Store, ctx context.Context, id string) error {
			return st.DeleteJob(ctx, id)
		}},
		{"DeleteJob of a finished job", true, func(st *store.Store, ctx context.Context, id string) error {
			return st.DeleteJob(ctx, id)
		}},
		{"DeleteHistory of a finished job", true, func(st *store.Store, ctx context.Context, id string) error {
			_, _, err := st.DeleteHistory(ctx, id)
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, path := openTestStorePath(t)
			raw := openRaw(t, path)
			srv := createQuotaServer(t, st, 1000, 0)
			job := createJob(t, st, "usage.stays")
			if err := st.SaveProgress(t.Context(), store.Progress{
				At:      at(1, 12, 0),
				Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 6, Bytes: 600}},
			}); err != nil {
				t.Fatalf("SaveProgress: %v", err)
			}
			if tt.finish {
				if err := st.FinishJob(t.Context(), finishInput(job, store.StateCompleted, baseTime)); err != nil {
					t.Fatalf("FinishJob: %v", err)
				}
			}

			if err := tt.del(st, t.Context(), job.ID); err != nil {
				t.Fatalf("delete: %v", err)
			}

			if n := rawCount(t, raw, "SELECT COUNT(*) FROM job_servers WHERE job_id = ?", job.ID); n != 0 {
				t.Errorf("job_servers has %d rows of the deleted job, want 0", n)
			}
			wantUsageRows(t, raw, srv.ID, usageRow{"2025-03-01", 6, 600})
			if got := quotaUsed(t, st, srv.ID); got != 600 {
				t.Errorf("QuotaUsedBytes = %d, want 600", got)
			}
			totals, err := st.ServerUsageTotals(t.Context(), at(1, 12, 0))
			if err != nil {
				t.Fatalf("ServerUsageTotals: %v", err)
			}
			if want := (store.UsageTotals{TodayBytes: 600, MonthBytes: 600, TotalBytes: 600}); totals[srv.ID] != want {
				t.Errorf("ServerUsageTotals[%s] = %+v, want %+v", srv.ID, totals[srv.ID], want)
			}
		})
	}
}

// 0006_stats.sql: server_usage has no foreign key any more (statistics are
// durable, ROADMAP M13), so DeleteServer keeps the server's rows. Its
// usage totals, which only serve Server.usage, leave the deleted server
// out.
func TestDeleteServerKeepsServerUsage(t *testing.T) {
	st, path := openTestStorePath(t)
	raw := openRaw(t, path)
	gone := createQuotaServer(t, st, 1000, 0)
	kept := createQuotaServer(t, st, 1000, 0)
	job := createJob(t, st, "cascade")
	for _, p := range []store.Progress{
		{At: at(1, 12, 0), Servers: []store.ServerUsage{
			{JobID: job.ID, ServerID: gone.ID, Articles: 1, Bytes: 10},
			{JobID: job.ID, ServerID: kept.ID, Articles: 2, Bytes: 20},
		}},
		{At: at(2, 12, 0), Servers: []store.ServerUsage{
			{JobID: job.ID, ServerID: gone.ID, Articles: 3, Bytes: 30},
			{JobID: job.ID, ServerID: kept.ID, Articles: 4, Bytes: 40},
		}},
	} {
		if err := st.SaveProgress(t.Context(), p); err != nil {
			t.Fatalf("SaveProgress: %v", err)
		}
	}
	if n := rawCount(t, raw, "SELECT COUNT(*) FROM server_usage WHERE server_id = ?", gone.ID); n != 2 {
		t.Fatalf("server_usage rows before delete = %d, want 2", n)
	}

	if err := st.DeleteServer(t.Context(), gone.ID); err != nil {
		t.Fatalf("DeleteServer: %v", err)
	}

	if n := rawCount(t, raw, "SELECT COUNT(*) FROM server_usage WHERE server_id = ?", gone.ID); n != 2 {
		t.Errorf("server_usage has %d rows of the deleted server, want 2 (kept for statistics)", n)
	}
	wantUsageRows(t, raw, kept.ID, usageRow{"2025-03-01", 2, 20}, usageRow{"2025-03-02", 4, 40})
	totals, err := st.ServerUsageTotals(t.Context(), at(2, 12, 0))
	if err != nil {
		t.Fatalf("ServerUsageTotals: %v", err)
	}
	if _, ok := totals[gone.ID]; ok {
		t.Errorf("ServerUsageTotals still has the deleted server: %+v", totals[gone.ID])
	}
	if want := (store.UsageTotals{TodayBytes: 40, MonthBytes: 60, TotalBytes: 60}); totals[kept.ID] != want {
		t.Errorf("ServerUsageTotals[kept] = %+v, want %+v", totals[kept.ID], want)
	}
}

// 0005_server_usage.sql upgrades a version-4 database without touching its
// rows: existing servers get quota 0 and used 0, and the usage table works.
// The version-4 file is made by dropping what 0005 and 0006 added, which
// leaves the schema as 0001 to 0004 created it. "Usage from before the upgrade is not
// backfilled" (docs/block-accounts.md).
func TestMigration0005UpgradesExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v4.db")
	st := openUnmanaged(t, path)
	srv, err := st.CreateServer(t.Context(), baseServerInput())
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}
	job := createJob(t, st, "before.upgrade.0005")
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	raw := openRaw(t, path)
	for _, q := range []string{
		"DROP TABLE job_stats",
		"DROP TABLE indexer_usage",
		"ALTER TABLE jobs DROP COLUMN indexer",
		"DROP TABLE server_usage",
		"ALTER TABLE servers DROP COLUMN quota_bytes",
		"ALTER TABLE servers DROP COLUMN quota_used_bytes",
		"PRAGMA user_version = 4",
	} {
		rawExec(t, raw, q)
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
	if v := userVersion(t, openRaw(t, path)); v != 6 {
		t.Errorf("user_version after upgrade = %d, want 6", v)
	}
	got, err := st2.Server(t.Context(), srv.ID)
	if err != nil {
		t.Fatalf("Server after upgrade: %v", err)
	}
	if got.Name != srv.Name || got.Password != "hunter2" || got.QuotaBytes != 0 || got.QuotaUsedBytes != 0 {
		t.Errorf("server after upgrade = %+v, want the old fields and quota 0, 0", got)
	}
	totals, err := st2.ServerUsageTotals(t.Context(), time.Now())
	if err != nil || len(totals) != 0 {
		t.Errorf("ServerUsageTotals after upgrade = %v, %v; want empty, nil", totals, err)
	}
	if err := st2.SaveProgress(t.Context(), store.Progress{
		At:      at(1, 12, 0),
		Servers: []store.ServerUsage{{JobID: job.ID, ServerID: srv.ID, Articles: 1, Bytes: 5}},
	}); err != nil {
		t.Fatalf("SaveProgress after upgrade: %v", err)
	}
	wantUsageRows(t, openRaw(t, path), srv.ID, usageRow{"2025-03-01", 1, 5})
}
