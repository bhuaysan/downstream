package api

import (
	"cmp"
	"strings"
	"time"

	"downstream/internal/engine"
	"downstream/internal/indexer"
	"downstream/internal/nzb"
	"downstream/internal/search"
	"downstream/internal/store"
)

// Converters from the engine and store types to the wire types of dto.go.

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func timePtr(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := formatTime(t)
	return &s
}

// stringPtr maps "" to null.
func stringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func secondsPtr(d *time.Duration) *int64 {
	if d == nil {
		return nil
	}
	s := int64(d.Round(time.Second) / time.Second)
	return &s
}

func jobToDTO(v engine.JobView) jobDTO {
	return jobDTO{
		ID:              v.ID,
		Name:            v.Name,
		Category:        v.Category,
		State:           string(v.State),
		Position:        v.Position,
		SizeBytes:       v.SizeBytes,
		DoneBytes:       v.DoneBytes,
		Speed:           v.Speed,
		ETASeconds:      secondsPtr(v.ETA),
		StageProgress:   v.StageProgress,
		MissingArticles: v.MissingArticles,
		TotalArticles:   v.TotalArticles,
		Source:          string(v.Source),
		AddedAt:         formatTime(v.AddedAt),
		PausedReason:    stringPtr(v.PausedReason),
	}
}

func queueToDTO(q engine.QueueView) queueSnapshotDTO {
	jobs := make([]jobDTO, len(q.Jobs))
	for i, j := range q.Jobs {
		jobs[i] = jobToDTO(j)
	}
	return queueSnapshotDTO{Jobs: jobs, Paused: q.Paused, Seq: q.Seq}
}

func jobDetailToDTO(d engine.JobDetailView) jobDetailDTO {
	files := make([]jobFileDTO, len(d.Files))
	for i, f := range d.Files {
		files[i] = jobFileDTO{
			Name: f.Name, SizeBytes: f.SizeBytes, DoneBytes: f.DoneBytes,
			Kind: fileKind(f.Kind), HeldBack: f.HeldBack,
		}
	}
	servers := make([]serverUsageDTO, len(d.Servers))
	for i, s := range d.Servers {
		servers[i] = serverUsageDTO{
			ServerID: s.ServerID, ServerName: s.ServerName, Articles: s.Articles, Bytes: s.Bytes,
		}
	}
	stages := make([]stageTimingDTO, len(d.Stages))
	for i, s := range d.Stages {
		stages[i] = stageTimingDTO{Stage: string(s.Stage), StartedAt: formatTime(s.StartedAt)}
		// A running stage has no duration yet; the terminal stage has none
		// to wait for, so it shows 0.
		terminal := s.Stage == store.StateCompleted || s.Stage == store.StateFailed
		if !s.Open || terminal {
			secs := s.Duration.Seconds()
			stages[i].DurationSeconds = &secs
		}
	}
	logs := make([]stageLogEntryDTO, len(d.Log))
	for i, l := range d.Log {
		logs[i] = stageLogEntryDTO{
			At: formatTime(l.At), Stage: string(l.Stage), Level: l.Level, Message: l.Message,
		}
	}
	return jobDetailDTO{
		Job:           jobToDTO(d.Job),
		Files:         files,
		Servers:       servers,
		Stages:        stages,
		Log:           logs,
		OutputPath:    stringPtr(d.OutputPath),
		FailureReason: stringPtr(d.FailureReason),
		FailureOutput: stringPtr(d.FailureOutput),
		RetryStages:   retryStagesToDTO(d.RetryStages),
	}
}

// fileKind maps nzb.Kind.String() to the kind of docs/api.md: archives and
// everything else are "data".
func fileKind(k string) string {
	switch k {
	case nzb.KindPar2Index.String():
		return "par2"
	case nzb.KindPar2Volume.String():
		return "par2-recovery"
	default:
		return "data"
	}
}

func statusToDTO(s engine.StatusView) statusDTO {
	var limit *int64
	if s.SpeedLimit > 0 {
		limit = &s.SpeedLimit
	}
	var free *int64
	if s.FreeBytes >= 0 {
		free = &s.FreeBytes
	}
	var stage *string
	if s.CurrentStage != "" {
		cs := string(s.CurrentStage)
		stage = &cs
	}
	warnings := make([]statusWarningDTO, len(s.Warnings))
	for i, w := range s.Warnings {
		warnings[i] = statusWarningDTO{
			Kind: string(w.Kind), Message: w.Message, SubjectID: stringPtr(cmp.Or(w.ServerID, w.JobID)),
		}
	}
	history := make([]int64, len(s.SpeedHistory))
	copy(history, s.SpeedHistory)
	return statusDTO{
		Speed:          s.Speed,
		Paused:         s.Paused,
		SpeedLimit:     limit,
		JobsActive:     s.JobsActive,
		QueueLeftBytes: s.QueueLeftBytes,
		ETASeconds:     secondsPtr(s.ETA),
		CurrentStage:   stage,
		DownloadPath:   s.DownloadPath,
		FreeBytes:      free,
		Warnings:       warnings,
		SpeedHistory:   history,
	}
}

func historyToDTO(h store.HistoryEntry) historyItemDTO {
	return historyItemDTO{
		ID:              h.JobID,
		Name:            h.Name,
		Category:        h.Category,
		Status:          string(h.Status),
		SizeBytes:       h.SizeBytes,
		FinishedAt:      formatTime(h.FinishedAt),
		DurationSeconds: h.Duration.Seconds(),
		OutputPath:      stringPtr(h.OutputPath),
		FailureReason:   stringPtr(h.FailureReason),
		FailedStage:     stringPtr(string(h.FailedStage)),
		RetryStages:     retryStagesToDTO(engine.RetryStages(h)),
	}
}

// retryStagesToDTO returns the stage names; never nil, so it encodes as [].
func retryStagesToDTO(stages []engine.RetryStage) []string {
	out := make([]string, len(stages))
	for i, s := range stages {
		out[i] = string(s)
	}
	return out
}

// serverToDTO converts s; u is its usage from store.ServerUsageTotals
// (zero for a server without downloads).
func serverToDTO(s store.Server, u store.UsageTotals) serverDTO {
	status := string(s.Status)
	if !s.Enabled {
		status = "disabled"
	}
	return serverDTO{
		ID:             s.ID,
		Name:           s.Name,
		Host:           s.Host,
		Port:           s.Port,
		TLS:            s.TLS,
		Username:       s.Username,
		HasPassword:    s.Password != "",
		Connections:    s.Connections,
		Priority:       s.Priority,
		Enabled:        s.Enabled,
		Status:         status,
		LastTestedAt:   timePtr(s.LastTestedAt),
		QuotaBytes:     s.QuotaBytes,
		QuotaUsedBytes: s.QuotaUsedBytes,
		Usage: serverUsageTotalsDTO{
			TodayBytes: u.TodayBytes,
			MonthBytes: u.MonthBytes,
			TotalBytes: u.TotalBytes,
		},
	}
}

func (in serverInputDTO) toStore() store.ServerInput {
	return store.ServerInput{
		Name:           in.Name,
		Host:           in.Host,
		Port:           in.Port,
		TLS:            in.TLS,
		Username:       in.Username,
		Password:       in.Password,
		Connections:    in.Connections,
		Priority:       in.Priority,
		Enabled:        in.Enabled,
		QuotaBytes:     in.QuotaBytes,
		QuotaUsedBytes: in.QuotaUsedBytes,
	}
}

func categoryToDTO(c store.Category) categoryDTO {
	ids := c.IndexerCategories
	if ids == nil {
		ids = []int{}
	}
	return categoryDTO{
		ID:                c.ID,
		Name:              c.Name,
		Folder:            c.Folder,
		IndexerCategories: ids,
		PostProcess:       c.PostProcess,
		IsDefault:         c.IsDefault,
	}
}

func indexerToDTO(ix store.Indexer) indexerDTO {
	status := string(ix.Status)
	if !ix.Enabled {
		status = "disabled"
	}
	return indexerDTO{
		ID:           ix.ID,
		Name:         ix.Name,
		URL:          ix.URL,
		HasAPIKey:    ix.APIKey != "",
		Enabled:      ix.Enabled,
		Status:       status,
		LastSearchAt: timePtr(ix.LastSearchAt),
	}
}

// capsToDTO maps caps to IndexerCaps: the available search types in the
// order search, tv-search, movie-search, and the category tree.
func capsToDTO(c indexer.Caps) indexerCapsDTO {
	types := []string{}
	for _, t := range []struct {
		fn   indexer.Function
		name string
	}{
		{indexer.FuncSearch, "search"},
		{indexer.FuncTVSearch, "tv-search"},
		{indexer.FuncMovie, "movie-search"},
	} {
		if c.Available(t.fn) {
			types = append(types, t.name)
		}
	}
	cats := make([]indexerCategoryDTO, len(c.Categories))
	for i, cat := range c.Categories {
		subs := make([]indexerSubcategoryDTO, len(cat.Subcategories))
		for j, sub := range cat.Subcategories {
			subs[j] = indexerSubcategoryDTO{ID: sub.ID, Name: sub.Name}
		}
		cats[i] = indexerCategoryDTO{ID: cat.ID, Name: cat.Name, Subcategories: subs}
	}
	return indexerCapsDTO{SearchTypes: types, Categories: cats}
}

// snapshotToDTO maps a search run to SearchSnapshot. Every slice encodes
// as []. Item.NZBURL, which may carry the indexer key, is never copied.
func snapshotToDTO(s search.Snapshot) searchSnapshotDTO {
	ixs := make([]indexerSearchStatusDTO, len(s.Indexers))
	for i, st := range s.Indexers {
		ixs[i] = indexerSearchStatusDTO{
			IndexerID:   st.IndexerID,
			IndexerName: st.IndexerName,
			State:       string(st.State),
			ResultCount: st.ResultCount,
			Error:       stringPtr(st.Error),
		}
		if st.State != search.IndexerSearching {
			ms := st.Duration.Milliseconds()
			ixs[i].DurationMs = &ms
		}
	}
	results := make([]searchResultDTO, len(s.Results))
	for i, r := range s.Results {
		results[i] = resultToDTO(r)
	}
	facets := make([]facetDTO, len(s.Facets))
	for i, f := range s.Facets {
		vals := make([]facetValueDTO, len(f.Values))
		for j, v := range f.Values {
			vals[j] = facetValueDTO{Value: v.Value, Count: v.Count, Operator: v.Operator}
		}
		facets[i] = facetDTO{Key: string(f.Key), Label: f.Label, Values: vals}
	}
	problems := make([]queryProblemDTO, len(s.Problems))
	for i, p := range s.Problems {
		problems[i] = queryProblemDTO{Start: p.Start, End: p.End, Message: p.Message}
	}
	return searchSnapshotDTO{
		ID:       s.ID,
		Query:    s.Query,
		Sort:     string(s.Sort),
		Running:  s.Running,
		Revision: s.Revision,
		Indexers: ixs,
		Results:  results,
		Facets:   facets,
		Problems: problems,
	}
}

func resultToDTO(r search.Result) searchResultDTO {
	sources := make([]releaseSourceDTO, len(r.Sources))
	for i, src := range r.Sources {
		sources[i] = releaseSourceDTO{
			IndexerID:   src.IndexerID,
			IndexerName: src.IndexerName,
			PublishedAt: timePtr(src.Item.PostedAt),
			DetailsURL:  stringPtr(src.Item.DetailsURL),
			Category:    src.CategoryName,
		}
		if src.Item.Grabs >= 0 {
			grabs := src.Item.Grabs
			sources[i].Grabs = &grabs
		}
	}
	return searchResultDTO{
		ID:                r.ID,
		Title:             r.Title,
		SizeBytes:         r.Size,
		PublishedAt:       timePtr(r.PublishedAt),
		Sources:           sources,
		Info:              releaseInfoToDTO(r.Info),
		SuggestedCategory: r.SuggestedCategory,
		AlreadyDownloaded: r.AlreadyDownloaded,
		InQueue:           r.InQueue,
	}
}

// releaseInfoToDTO maps ReleaseInfo: empty strings, season and episode -1
// and year 0 are null; HDR and audio values are joined with a space.
func releaseInfoToDTO(in search.ReleaseInfo) releaseInfoDTO {
	out := releaseInfoDTO{
		Resolution: stringPtr(in.Resolution),
		Source:     stringPtr(in.Source),
		Codec:      stringPtr(in.Codec),
		HDR:        stringPtr(strings.Join(in.HDR, " ")),
		Audio:      stringPtr(strings.Join(in.Audio, " ")),
		Group:      stringPtr(in.Group),
	}
	if in.Season >= 0 {
		season := in.Season
		out.Season = &season
	}
	if in.Episode >= 0 {
		episode := in.Episode
		out.Episode = &episode
	}
	if in.Year != 0 {
		year := in.Year
		out.Year = &year
	}
	return out
}
