package api

import (
	"time"

	"downstream/internal/engine"
	"downstream/internal/nzb"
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
	}
}

func queueToDTO(q engine.QueueView) queueSnapshotDTO {
	jobs := make([]jobDTO, len(q.Jobs))
	for i, j := range q.Jobs {
		jobs[i] = jobToDTO(j)
	}
	return queueSnapshotDTO{Jobs: jobs, Paused: q.Paused}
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
		if s.Duration > 0 {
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
			Kind: string(w.Kind), Message: w.Message, SubjectID: stringPtr(w.ServerID),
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
	}
}

func serverToDTO(s store.Server) serverDTO {
	status := string(s.Status)
	if !s.Enabled {
		status = "disabled"
	}
	return serverDTO{
		ID:           s.ID,
		Name:         s.Name,
		Host:         s.Host,
		Port:         s.Port,
		TLS:          s.TLS,
		Username:     s.Username,
		HasPassword:  s.Password != "",
		Connections:  s.Connections,
		Priority:     s.Priority,
		Enabled:      s.Enabled,
		Status:       status,
		LastTestedAt: timePtr(s.LastTestedAt),
	}
}

func (in serverInputDTO) toStore() store.ServerInput {
	return store.ServerInput{
		Name:        in.Name,
		Host:        in.Host,
		Port:        in.Port,
		TLS:         in.TLS,
		Username:    in.Username,
		Password:    in.Password,
		Connections: in.Connections,
		Priority:    in.Priority,
		Enabled:     in.Enabled,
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
