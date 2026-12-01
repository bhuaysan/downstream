package store

import (
	"context"
	"errors"
	"time"
)

// errNotImplemented marks the M13 statistics stubs. T2 implements them and
// removes it (the pre-commit hook skips this package's tests while it
// exists).
var errNotImplemented = errors.New("not implemented")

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
	return StatsQuery{}, errNotImplemented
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
	return Stats{}, errNotImplemented
}

// ResetStats deletes every statistics row in one transaction: job_stats,
// server_usage and indexer_usage. Server.usage (ServerUsageTotals)
// therefore starts again at zero; servers.quota_used_bytes is not touched.
func (s *Store) ResetStats(ctx context.Context) error {
	return errNotImplemented
}

// RecordIndexerSearch books one search of the named indexer on the local
// day of at: searches + 1, latency_ms_sum + latency in whole
// milliseconds, and errors + 1 when failed (an error or a timeout; a
// failed search still counts as a search and its latency is booked).
func (s *Store) RecordIndexerSearch(ctx context.Context, name string, at time.Time, latency time.Duration, failed bool) error {
	return errNotImplemented
}

// RecordIndexerGrab books one grab (an NZB fetched from the named indexer
// and queued) on the local day of at.
func (s *Store) RecordIndexerGrab(ctx context.Context, name string, at time.Time) error {
	return errNotImplemented
}
