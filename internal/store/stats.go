package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// ErrInvalidStatsQuery means the range or bucket of a statistics query is
// not one of the documented values. The API answers it with 400.
var ErrInvalidStatsQuery = errors.New("store: invalid statistics range or bucket")

// StatsRange is the period a statistics query covers, ending today.
type StatsRange string

// Statistics ranges (docs/api.md "Statistics"). Days are local calendar
// days (time.Local), today included: 7d is today and the six days before.
const (
	StatsRange7d  StatsRange = "7d"
	StatsRange30d StatsRange = "30d"
	StatsRange90d StatsRange = "90d"
	StatsRange1y  StatsRange = "1y"
	StatsRangeAll StatsRange = "all"
)

// StatsBucket is the width of one entry of Stats.Series.
type StatsBucket string

// Statistics buckets. A week starts on Monday; the key of every bucket is
// its first day (YYYY-MM-DD).
const (
	StatsBucketDay   StatsBucket = "day"
	StatsBucketWeek  StatsBucket = "week"
	StatsBucketMonth StatsBucket = "month"
)

// StatsQuery is what Stats aggregates over.
type StatsQuery struct {
	Range  StatsRange
	Bucket StatsBucket
	// Now fixes "today" (its local day is Stats.To); the zero time means
	// time.Now().
	Now time.Time
}

// ParseStatsQuery builds a StatsQuery from the query parameters of GET
// /api/stats. An empty rangeParam means 30d; an empty bucketParam means
// the range's default: day for 7d and 30d, week for 90d, month for 1y and
// all. Any other value of either is ErrInvalidStatsQuery. now becomes
// StatsQuery.Now.
func ParseStatsQuery(rangeParam, bucketParam string, now time.Time) (StatsQuery, error) {
	q := StatsQuery{Range: StatsRange(rangeParam), Bucket: StatsBucket(bucketParam), Now: now}
	if rangeParam == "" {
		q.Range = StatsRange30d
	}
	switch q.Range {
	case StatsRange7d, StatsRange30d, StatsRange90d, StatsRange1y, StatsRangeAll:
	default:
		return StatsQuery{}, fmt.Errorf("range %q: %w", rangeParam, ErrInvalidStatsQuery)
	}
	switch q.Bucket {
	case "":
		switch q.Range {
		case StatsRange7d, StatsRange30d:
			q.Bucket = StatsBucketDay
		case StatsRange90d:
			q.Bucket = StatsBucketWeek
		default:
			q.Bucket = StatsBucketMonth
		}
	case StatsBucketDay, StatsBucketWeek, StatsBucketMonth:
	default:
		return StatsQuery{}, fmt.Errorf("bucket %q: %w", bucketParam, ErrInvalidStatsQuery)
	}
	return q, nil
}

// Stats is the aggregate GET /api/stats returns. Days are YYYY-MM-DD in
// the local time zone. Slices are never nil (empty when there is no data).
type Stats struct {
	Range  StatsRange
	Bucket StatsBucket
	// From is the first day of the range, "" for StatsRangeAll.
	From string
	// To is today.
	To string
	// Since is the first day with any recorded statistic (job_stats,
	// server_usage or indexer_usage), "" when nothing is recorded.
	Since  string
	Totals StatsTotals
	// Series has one entry per bucket from From (or, for all, the bucket
	// of Since) to the bucket of To, oldest first, zero-filled. Empty when
	// From is "" and Since is "".
	Series     []StatsPoint
	Servers    []ServerStats
	Indexers   []IndexerStats
	Categories []CategoryStats
	Failures   []FailureStats
	PostProc   PostProcStats
}

// StatsTotals are the headline numbers. Everything except LifetimeBytes
// is limited to the range.
type StatsTotals struct {
	// LifetimeBytes is the sum of all server_usage bytes, range ignored.
	LifetimeBytes int64
	// RangeBytes is the sum of server_usage bytes in the range.
	RangeBytes    int64
	JobsCompleted int64
	JobsFailed    int64
	// SuccessRate is completed / (completed + failed); nil without jobs.
	SuccessRate *float64
	// AvgSpeedBps is the sum of job_stats.downloaded_bytes divided by the
	// sum of download_secs of the jobs in range that downloaded
	// (download_secs not NULL), rounded; nil when that time is 0 or NULL.
	AvgSpeedBps *int64
	// Articles and MissingArticles are server_usage articles and missing
	// in range.
	Articles        int64
	MissingArticles int64
}

// StatsPoint is one bucket of the series.
type StatsPoint struct {
	// Bucket is the first day of the bucket.
	Bucket string
	Bytes  int64
	// ByServer splits Bytes by server, in the order of Stats.Servers;
	// servers without bytes in this bucket are left out.
	ByServer []ServerBytes
}

// ServerBytes is one server's part of a StatsPoint.
type ServerBytes struct {
	Server string
	Bytes  int64
}

// ServerStats is one server's usage in range, from server_usage. Rows are
// grouped by server id; Name is the server's current name, or the last
// server_name snapshot when the server was deleted (Deleted).
type ServerStats struct {
	Name     string
	Deleted  bool
	Bytes    int64
	Articles int64
	Missing  int64
	// Share is Bytes / StatsTotals.RangeBytes, 0 when RangeBytes is 0.
	Share float64
}

// IndexerStats is one indexer's activity in range: searches, errors,
// latency and grabs from indexer_usage, completed and failed from
// job_stats.indexer. Deleted means no indexer has this name any more.
type IndexerStats struct {
	Name     string
	Deleted  bool
	Searches int64
	Errors   int64
	// AvgLatencyMs is latency_ms_sum / searches, rounded; nil with no
	// searches.
	AvgLatencyMs *int64
	Grabs        int64
	Completed    int64
	Failed       int64
}

// CategoryStats counts the finished jobs in range of one category and
// their downloaded bytes. Jobs without a category name count as
// "Default".
type CategoryStats struct {
	Name  string
	Jobs  int64
	Bytes int64
}

// FailureStats counts the failed jobs in range that failed in Stage
// (downloading, verifying, repairing, extracting or cleaning).
type FailureStats struct {
	Stage JobState
	Jobs  int64
}

// PostProcStats summarizes post-processing of the finished jobs in range.
// A job "ran" a stage when its job_stats seconds for it are not NULL.
type PostProcStats struct {
	Jobs     int64
	Repaired int64
	// RepairRate is Repaired / Jobs; nil with no jobs.
	RepairRate *float64
	// The averages are over the jobs that ran the stage; nil if none did.
	AvgVerifySecs  *float64
	AvgRepairSecs  *float64
	AvgExtractSecs *float64
}

// Stats aggregates the statistics for q (docs/api.md "Statistics").
// Statistics are durable: they come only from job_stats, server_usage and
// indexer_usage, which keep their rows when history entries, jobs,
// servers or indexers are deleted. Ordering: Servers by bytes, Indexers
// by searches, Categories by bytes, Failures by jobs, each descending
// (ties by name or stage).
func (s *Store) Stats(ctx context.Context, q StatsQuery) (Stats, error) {
	now := q.Now
	if now.IsZero() {
		now = time.Now()
	}
	out := Stats{
		Range: q.Range, Bucket: q.Bucket, To: now.In(time.Local).Format(dayLayout),
		Series: []StatsPoint{}, Servers: []ServerStats{}, Indexers: []IndexerStats{},
		Categories: []CategoryStats{}, Failures: []FailureStats{},
	}
	if days, ok := map[StatsRange]int{StatsRange7d: 7, StatsRange30d: 30, StatsRange90d: 90, StatsRange1y: 365}[q.Range]; ok {
		to, err := time.Parse(dayLayout, out.To)
		if err != nil {
			return Stats{}, fmt.Errorf("stats: parse today: %w", err)
		}
		out.From = to.AddDate(0, 0, 1-days).Format(dayLayout)
	}
	// An empty From is an open lower bound: every day string sorts after it.
	from, to := out.From, out.To

	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(d), '') FROM (
		SELECT MIN(day) AS d FROM job_stats UNION ALL SELECT MIN(day) FROM server_usage
		UNION ALL SELECT MIN(day) FROM indexer_usage)`).Scan(&out.Since); err != nil {
		return Stats{}, fmt.Errorf("stats: first day: %w", err)
	}
	if err := s.statsServers(ctx, &out, from, to); err != nil {
		return Stats{}, err
	}
	if err := s.statsJobs(ctx, &out, from, to); err != nil {
		return Stats{}, err
	}
	if err := s.statsIndexers(ctx, &out, from, to); err != nil {
		return Stats{}, err
	}
	return out, nil
}

// ResetStats deletes every statistics row in one transaction: job_stats,
// server_usage and indexer_usage. Server.usage (ServerUsageTotals)
// therefore starts again at zero; servers.quota_used_bytes is not touched.
func (s *Store) ResetStats(ctx context.Context) error {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, stmt := range []string{
			"DELETE FROM job_stats", "DELETE FROM server_usage", "DELETE FROM indexer_usage",
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", stmt, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("reset statistics: %w", err)
	}
	return nil
}

// RecordIndexerSearch books one search of the named indexer on the local
// day of at: searches + 1, latency_ms_sum + latency in whole
// milliseconds, and errors + 1 when failed (an error or a timeout; a
// failed search still counts as a search and its latency is booked).
func (s *Store) RecordIndexerSearch(ctx context.Context, name string, at time.Time, latency time.Duration, failed bool) error {
	failures := 0
	if failed {
		failures = 1
	}
	ms := int64(math.Round(float64(latency) / float64(time.Millisecond)))
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO indexer_usage (indexer_name, day, searches, errors, latency_ms_sum) VALUES (?, ?, 1, ?, ?)
		 ON CONFLICT (indexer_name, day) DO UPDATE SET searches = searches + 1,
		   errors = errors + excluded.errors, latency_ms_sum = latency_ms_sum + excluded.latency_ms_sum`,
		name, localDay(at), failures, ms)
	if err != nil {
		return fmt.Errorf("record search of indexer %q: %w", name, err)
	}
	return nil
}

// RecordIndexerGrab books one grab (an NZB the named indexer delivered)
// on the local day of at. It is booked on delivery, before the NZB is
// queued, so a grab that cannot be queued still counts: an indexer's
// completed + failed can be lower than its grabs.
func (s *Store) RecordIndexerGrab(ctx context.Context, name string, at time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO indexer_usage (indexer_name, day, grabs) VALUES (?, ?, 1)
		 ON CONFLICT (indexer_name, day) DO UPDATE SET grabs = grabs + 1`,
		name, localDay(at))
	if err != nil {
		return fmt.Errorf("record grab from indexer %q: %w", name, err)
	}
	return nil
}

const dayLayout = "2006-01-02"

// localDay is the local calendar day of t; the zero time means now.
func localDay(t time.Time) string {
	if t.IsZero() {
		t = time.Now()
	}
	return t.In(time.Local).Format(dayLayout)
}

// bucketKey returns the first day of the bucket that contains day.
func bucketKey(day string, b StatsBucket) (string, error) {
	d, err := time.Parse(dayLayout, day)
	if err != nil {
		return "", fmt.Errorf("parse day %q: %w", day, err)
	}
	switch b {
	case StatsBucketWeek:
		d = d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
	case StatsBucketMonth:
		d = d.AddDate(0, 0, 1-d.Day())
	}
	return d.Format(dayLayout), nil
}

// nextBucket returns the key of the bucket after the one starting at key.
func nextBucket(key string, b StatsBucket) (string, error) {
	d, err := time.Parse(dayLayout, key)
	if err != nil {
		return "", fmt.Errorf("parse day %q: %w", key, err)
	}
	switch b {
	case StatsBucketWeek:
		d = d.AddDate(0, 0, 7)
	case StatsBucketMonth:
		d = d.AddDate(0, 1, 0)
	default:
		d = d.AddDate(0, 0, 1)
	}
	return d.Format(dayLayout), nil
}

// serverAgg is one server id's usage in range.
type serverAgg struct {
	id, name                string
	live                    bool
	bytes, articles, missed int64
}

// statsServers fills the series, the servers table and the server totals
// from server_usage. Rows are read per server and day and added up here,
// because the bucket of a day (Monday weeks, calendar months) is not
// worth expressing in SQL.
func (s *Store) statsServers(ctx context.Context, out *Stats, from, to string) error {
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(bytes), 0) FROM server_usage").
		Scan(&out.Totals.LifetimeBytes); err != nil {
		return fmt.Errorf("stats: lifetime bytes: %w", err)
	}
	current, err := s.serverNames(ctx)
	if err != nil {
		return err
	}

	type dayRow struct {
		id, day string
		bytes   int64
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT server_id, server_name, day, bytes, articles, missing FROM server_usage
		 WHERE day >= ? AND day <= ? ORDER BY day`, from, to)
	if err != nil {
		return fmt.Errorf("stats: server usage: %w", err)
	}
	defer func() { _ = rows.Close() }()
	agg := map[string]*serverAgg{}
	var days []dayRow
	for rows.Next() {
		var id, name, day string
		var b, a, m int64
		if err := rows.Scan(&id, &name, &day, &b, &a, &m); err != nil {
			return fmt.Errorf("stats: server usage: %w", err)
		}
		sa := agg[id]
		if sa == nil {
			cur, live := current[id]
			sa = &serverAgg{id: id, name: cur, live: live}
			agg[id] = sa
		}
		if !sa.live && name != "" {
			sa.name = name // rows come oldest first: the last snapshot wins
		}
		sa.bytes += b
		sa.articles += a
		sa.missed += m
		days = append(days, dayRow{id, day, b})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("stats: server usage: %w", err)
	}

	list := make([]*serverAgg, 0, len(agg))
	for _, sa := range agg {
		list = append(list, sa)
		out.Totals.RangeBytes += sa.bytes
		out.Totals.Articles += sa.articles
		out.Totals.MissingArticles += sa.missed
	}
	slices.SortFunc(list, func(a, b *serverAgg) int {
		switch {
		case a.bytes != b.bytes:
			return cmpDesc(a.bytes, b.bytes)
		case a.name != b.name:
			return strings.Compare(a.name, b.name)
		}
		return strings.Compare(a.id, b.id)
	})
	rank := map[string]int{}
	for i, sa := range list {
		rank[sa.id] = i
		share := 0.0
		if out.Totals.RangeBytes > 0 {
			share = float64(sa.bytes) / float64(out.Totals.RangeBytes)
		}
		out.Servers = append(out.Servers, ServerStats{Name: sa.name, Deleted: !sa.live, Bytes: sa.bytes,
			Articles: sa.articles, Missing: sa.missed, Share: share})
	}

	first := from
	if first == "" {
		first = out.Since
	}
	if first == "" {
		return nil
	}
	start, err := bucketKey(first, out.Bucket)
	if err != nil {
		return err
	}
	end, err := bucketKey(to, out.Bucket)
	if err != nil {
		return err
	}
	index := map[string]int{}
	var perServer []map[int]int64
	for key := start; key <= end; {
		index[key] = len(out.Series)
		out.Series = append(out.Series, StatsPoint{Bucket: key, ByServer: []ServerBytes{}})
		perServer = append(perServer, map[int]int64{})
		if key, err = nextBucket(key, out.Bucket); err != nil {
			return err
		}
	}
	for _, d := range days {
		key, err := bucketKey(d.day, out.Bucket)
		if err != nil {
			return err
		}
		i, ok := index[key]
		if !ok {
			continue
		}
		out.Series[i].Bytes += d.bytes
		perServer[i][rank[d.id]] += d.bytes
	}
	for i, m := range perServer {
		for r := range list {
			if b := m[r]; b > 0 {
				out.Series[i].ByServer = append(out.Series[i].ByServer, ServerBytes{Server: list[r].name, Bytes: b})
			}
		}
	}
	return nil
}

// serverNames returns the current name of every server by id.
func (s *Store) serverNames(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name FROM servers")
	if err != nil {
		return nil, fmt.Errorf("stats: servers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("stats: servers: %w", err)
		}
		out[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("stats: servers: %w", err)
	}
	return out, nil
}

func cmpDesc(a, b int64) int {
	switch {
	case a > b:
		return -1
	case a < b:
		return 1
	}
	return 0
}

// statsJobs fills the job totals, categories, failures and post-processing
// from job_stats.
func (s *Store) statsJobs(ctx context.Context, out *Stats, from, to string) error {
	var dlBytes sql.NullInt64
	var dlSecs, verify, repair, extract sql.NullFloat64
	var repaired int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(status = 'completed'), 0), COALESCE(SUM(status = 'failed'), 0),
		        SUM(CASE WHEN download_secs IS NOT NULL THEN downloaded_bytes END), SUM(download_secs),
		        COUNT(repair_secs), AVG(verify_secs), AVG(repair_secs), AVG(extract_secs)
		 FROM job_stats WHERE day >= ? AND day <= ?`, from, to).
		Scan(&out.Totals.JobsCompleted, &out.Totals.JobsFailed, &dlBytes, &dlSecs,
			&repaired, &verify, &repair, &extract)
	if err != nil {
		return fmt.Errorf("stats: jobs: %w", err)
	}
	t := &out.Totals
	if n := t.JobsCompleted + t.JobsFailed; n > 0 {
		r := float64(t.JobsCompleted) / float64(n)
		t.SuccessRate = &r
	}
	if dlSecs.Valid && dlSecs.Float64 > 0 {
		v := int64(math.Round(float64(dlBytes.Int64) / dlSecs.Float64))
		t.AvgSpeedBps = &v
	}
	pp := &out.PostProc
	pp.Jobs, pp.Repaired = t.JobsCompleted+t.JobsFailed, repaired
	if pp.Jobs > 0 {
		r := float64(repaired) / float64(pp.Jobs)
		pp.RepairRate = &r
	}
	pp.AvgVerifySecs = nullFloatPtr(verify)
	pp.AvgRepairSecs = nullFloatPtr(repair)
	pp.AvgExtractSecs = nullFloatPtr(extract)

	crows, err := s.db.QueryContext(ctx,
		`SELECT COALESCE(NULLIF(category, ''), 'Default') AS name, COUNT(*), SUM(downloaded_bytes)
		 FROM job_stats WHERE day >= ? AND day <= ? GROUP BY name ORDER BY SUM(downloaded_bytes) DESC, name`, from, to)
	if err != nil {
		return fmt.Errorf("stats: categories: %w", err)
	}
	defer func() { _ = crows.Close() }()
	for crows.Next() {
		var c CategoryStats
		if err := crows.Scan(&c.Name, &c.Jobs, &c.Bytes); err != nil {
			return fmt.Errorf("stats: categories: %w", err)
		}
		out.Categories = append(out.Categories, c)
	}
	if err := crows.Err(); err != nil {
		return fmt.Errorf("stats: categories: %w", err)
	}

	// Ties go by pipeline stage order.
	frows, err := s.db.QueryContext(ctx,
		`SELECT failed_stage, COUNT(*) AS n FROM job_stats
		 WHERE status = 'failed' AND failed_stage <> '' AND day >= ? AND day <= ?
		 GROUP BY failed_stage ORDER BY n DESC,
		 CASE failed_stage WHEN 'downloading' THEN 1 WHEN 'verifying' THEN 2 WHEN 'repairing' THEN 3
		   WHEN 'extracting' THEN 4 WHEN 'cleaning' THEN 5 ELSE 6 END`, from, to)
	if err != nil {
		return fmt.Errorf("stats: failures: %w", err)
	}
	defer func() { _ = frows.Close() }()
	for frows.Next() {
		var f FailureStats
		if err := frows.Scan(&f.Stage, &f.Jobs); err != nil {
			return fmt.Errorf("stats: failures: %w", err)
		}
		out.Failures = append(out.Failures, f)
	}
	if err := frows.Err(); err != nil {
		return fmt.Errorf("stats: failures: %w", err)
	}
	return nil
}

func nullFloatPtr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}

// statsIndexers fills the indexers table: usage per name from
// indexer_usage, completed and failed jobs per name from job_stats. An
// indexer seen in only one of them is listed too.
func (s *Store) statsIndexers(ctx context.Context, out *Stats, from, to string) error {
	byName := map[string]*IndexerStats{}
	latency := map[string]int64{}
	get := func(name string) *IndexerStats {
		if x := byName[name]; x != nil {
			return x
		}
		x := &IndexerStats{Name: name, Deleted: true}
		byName[name] = x
		return x
	}
	urows, err := s.db.QueryContext(ctx,
		`SELECT indexer_name, SUM(searches), SUM(errors), SUM(latency_ms_sum), SUM(grabs) FROM indexer_usage
		 WHERE day >= ? AND day <= ? GROUP BY indexer_name`, from, to)
	if err != nil {
		return fmt.Errorf("stats: indexer usage: %w", err)
	}
	defer func() { _ = urows.Close() }()
	for urows.Next() {
		var name string
		var searches, errs, lat, grabs int64
		if err := urows.Scan(&name, &searches, &errs, &lat, &grabs); err != nil {
			return fmt.Errorf("stats: indexer usage: %w", err)
		}
		g := get(name)
		g.Searches, g.Errors, g.Grabs = searches, errs, grabs
		latency[name] = lat
	}
	if err := urows.Err(); err != nil {
		return fmt.Errorf("stats: indexer usage: %w", err)
	}
	jrows, err := s.db.QueryContext(ctx,
		`SELECT indexer, COALESCE(SUM(status = 'completed'), 0), COALESCE(SUM(status = 'failed'), 0) FROM job_stats
		 WHERE indexer <> '' AND day >= ? AND day <= ? GROUP BY indexer`, from, to)
	if err != nil {
		return fmt.Errorf("stats: indexer jobs: %w", err)
	}
	defer func() { _ = jrows.Close() }()
	for jrows.Next() {
		var name string
		var done, failed int64
		if err := jrows.Scan(&name, &done, &failed); err != nil {
			return fmt.Errorf("stats: indexer jobs: %w", err)
		}
		g := get(name)
		g.Completed, g.Failed = done, failed
	}
	if err := jrows.Err(); err != nil {
		return fmt.Errorf("stats: indexer jobs: %w", err)
	}
	nrows, err := s.db.QueryContext(ctx, "SELECT name FROM indexers")
	if err != nil {
		return fmt.Errorf("stats: indexers: %w", err)
	}
	defer func() { _ = nrows.Close() }()
	for nrows.Next() {
		var name string
		if err := nrows.Scan(&name); err != nil {
			return fmt.Errorf("stats: indexers: %w", err)
		}
		if x := byName[name]; x != nil {
			x.Deleted = false
		}
	}
	if err := nrows.Err(); err != nil {
		return fmt.Errorf("stats: indexers: %w", err)
	}
	for name, x := range byName {
		if x.Searches > 0 {
			v := int64(math.Round(float64(latency[name]) / float64(x.Searches)))
			x.AvgLatencyMs = &v
		}
		out.Indexers = append(out.Indexers, *x)
	}
	slices.SortFunc(out.Indexers, func(a, b IndexerStats) int {
		if a.Searches != b.Searches {
			return cmpDesc(a.Searches, b.Searches)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return nil
}
