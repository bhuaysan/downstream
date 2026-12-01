package api

import (
	"errors"
	"net/http"
	"time"

	"downstream/internal/store"
)

// msgStatsQuery is the 400 text of GET /api/stats.
const msgStatsQuery = "range must be 7d, 30d, 90d, 1y or all, and bucket day, week or month."

// getStats serves GET /api/stats?range=&bucket= (docs/api.md
// "Statistics").
func (h *handlers) getStats(w http.ResponseWriter, r *http.Request) {
	q, err := store.ParseStatsQuery(r.URL.Query().Get("range"), r.URL.Query().Get("bucket"), time.Now())
	if err != nil {
		if errors.Is(err, store.ErrInvalidStatsQuery) {
			writeError(w, http.StatusBadRequest, msgStatsQuery)
			return
		}
		h.fail(w, r, err)
		return
	}
	s, err := h.deps.Store.Stats(r.Context(), q)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStatsDTO(s))
}

// deleteStats serves DELETE /api/stats: it clears every statistic.
func (h *handlers) deleteStats(w http.ResponseWriter, r *http.Request) {
	if err := h.deps.Store.ResetStats(r.Context()); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// nullDay is a day that is "" when there is none, as a nullable string.
func nullDay(d string) *string {
	if d == "" {
		return nil
	}
	return &d
}

// toStatsDTO converts a Stats; slices stay non-nil so they encode as [].
func toStatsDTO(s store.Stats) statsDTO {
	t := s.Totals
	d := statsDTO{
		Range: string(s.Range), Bucket: string(s.Bucket), From: nullDay(s.From), To: s.To, Since: nullDay(s.Since),
		Totals: statsTotalsDTO{
			LifetimeBytes: t.LifetimeBytes, RangeBytes: t.RangeBytes, JobsCompleted: t.JobsCompleted,
			JobsFailed: t.JobsFailed, SuccessRate: t.SuccessRate, AvgSpeedBps: t.AvgSpeedBps,
			Articles: t.Articles, MissingArticles: t.MissingArticles,
		},
		Series:     make([]statsPointDTO, 0, len(s.Series)),
		Servers:    make([]serverStatsDTO, 0, len(s.Servers)),
		Indexers:   make([]indexerStatsDTO, 0, len(s.Indexers)),
		Categories: make([]categoryStatsDTO, 0, len(s.Categories)),
		Failures:   make([]failureStatsDTO, 0, len(s.Failures)),
		PostProc: postProcStatsDTO{
			Jobs: s.PostProc.Jobs, Repaired: s.PostProc.Repaired, RepairRate: s.PostProc.RepairRate,
			AvgVerifySecs: s.PostProc.AvgVerifySecs, AvgRepairSecs: s.PostProc.AvgRepairSecs,
			AvgExtractSecs: s.PostProc.AvgExtractSecs,
		},
	}
	for _, p := range s.Series {
		by := make([]serverBytesDTO, 0, len(p.ByServer))
		for _, sb := range p.ByServer {
			by = append(by, serverBytesDTO{Server: sb.Server, Bytes: sb.Bytes})
		}
		d.Series = append(d.Series, statsPointDTO{Bucket: p.Bucket, Bytes: p.Bytes, ByServer: by})
	}
	for _, v := range s.Servers {
		d.Servers = append(d.Servers, serverStatsDTO{Name: v.Name, Deleted: v.Deleted, Bytes: v.Bytes,
			Articles: v.Articles, Missing: v.Missing, Share: v.Share})
	}
	for _, v := range s.Indexers {
		d.Indexers = append(d.Indexers, indexerStatsDTO{Name: v.Name, Deleted: v.Deleted, Searches: v.Searches,
			Errors: v.Errors, AvgLatencyMs: v.AvgLatencyMs, Grabs: v.Grabs, Completed: v.Completed, Failed: v.Failed})
	}
	for _, v := range s.Categories {
		d.Categories = append(d.Categories, categoryStatsDTO{Name: v.Name, Jobs: v.Jobs, Bytes: v.Bytes})
	}
	for _, v := range s.Failures {
		d.Failures = append(d.Failures, failureStatsDTO{Stage: string(v.Stage), Jobs: v.Jobs})
	}
	return d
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
