//nolint:unused // M13 T1 stub: T2 uses the DTOs in getStats and drops this directive
package api

import "net/http"

// msgStatsNotImplemented is the 501 text of the statistics routes until
// M13 T2 implements them.
const msgStatsNotImplemented = "Statistics are not available yet."

// getStats serves GET /api/stats?range=&bucket= (docs/api.md
// "Statistics"): it parses the query with store.ParseStatsQuery, calls
// Store.Stats and answers 200 with a statsDTO. store.ErrInvalidStatsQuery
// is 400 "range must be 7d, 30d, 90d, 1y or all, and bucket day, week or
// month." Until T2 it answers 501.
func (h *handlers) getStats(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, msgStatsNotImplemented)
}

// deleteStats serves DELETE /api/stats: Store.ResetStats, then 204. Until
// T2 it answers 501.
func (h *handlers) deleteStats(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, msgStatsNotImplemented)
}

// statsDTO is Stats, the body of GET /api/stats. Days are local
// YYYY-MM-DD strings. Slices are never nil, so they encode as [] when
// empty.
type statsDTO struct {
	Range  string `json:"range"`
	Bucket string `json:"bucket"`
	// From is null for range "all".
	From *string `json:"from"`
	To   string  `json:"to"`
	// Since is null when nothing is recorded.
	Since      *string            `json:"since"`
	Totals     statsTotalsDTO     `json:"totals"`
	Series     []statsPointDTO    `json:"series"`
	Servers    []serverStatsDTO   `json:"servers"`
	Indexers   []indexerStatsDTO  `json:"indexers"`
	Categories []categoryStatsDTO `json:"categories"`
	Failures   []failureStatsDTO  `json:"failures"`
	PostProc   postProcStatsDTO   `json:"postproc"`
}

// statsTotalsDTO is StatsTotals.
type statsTotalsDTO struct {
	LifetimeBytes   int64    `json:"lifetimeBytes"`
	RangeBytes      int64    `json:"rangeBytes"`
	JobsCompleted   int64    `json:"jobsCompleted"`
	JobsFailed      int64    `json:"jobsFailed"`
	SuccessRate     *float64 `json:"successRate"`
	AvgSpeedBps     *int64   `json:"avgSpeedBps"`
	Articles        int64    `json:"articles"`
	MissingArticles int64    `json:"missingArticles"`
}

// statsPointDTO is StatsPoint: one bucket of the series.
type statsPointDTO struct {
	Bucket   string           `json:"bucket"`
	Bytes    int64            `json:"bytes"`
	ByServer []serverBytesDTO `json:"byServer"`
}

// serverBytesDTO is one server's part of a statsPointDTO.
type serverBytesDTO struct {
	Server string `json:"server"`
	Bytes  int64  `json:"bytes"`
}

// serverStatsDTO is ServerStats.
type serverStatsDTO struct {
	Name     string  `json:"name"`
	Deleted  bool    `json:"deleted"`
	Bytes    int64   `json:"bytes"`
	Articles int64   `json:"articles"`
	Missing  int64   `json:"missing"`
	Share    float64 `json:"share"`
}

// indexerStatsDTO is IndexerStats.
type indexerStatsDTO struct {
	Name         string `json:"name"`
	Deleted      bool   `json:"deleted"`
	Searches     int64  `json:"searches"`
	Errors       int64  `json:"errors"`
	AvgLatencyMs *int64 `json:"avgLatencyMs"`
	Grabs        int64  `json:"grabs"`
	Completed    int64  `json:"completed"`
	Failed       int64  `json:"failed"`
}

// categoryStatsDTO is CategoryStats.
type categoryStatsDTO struct {
	Name  string `json:"name"`
	Jobs  int64  `json:"jobs"`
	Bytes int64  `json:"bytes"`
}

// failureStatsDTO is FailureStats.
type failureStatsDTO struct {
	Stage string `json:"stage"`
	Jobs  int64  `json:"jobs"`
}

// postProcStatsDTO is PostProcStats.
type postProcStatsDTO struct {
	Jobs           int64    `json:"jobs"`
	Repaired       int64    `json:"repaired"`
	RepairRate     *float64 `json:"repairRate"`
	AvgVerifySecs  *float64 `json:"avgVerifySecs"`
	AvgRepairSecs  *float64 `json:"avgRepairSecs"`
	AvgExtractSecs *float64 `json:"avgExtractSecs"`
}
