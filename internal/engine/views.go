package engine

import (
	"cmp"
	"math"
	"slices"
	"time"

	"downstream/internal/store"
)

// JobView is a job with its live values, the engine's form of the Job in
// docs/api.md.
type JobView struct {
	ID       string
	Name     string
	Category string
	State    store.JobState
	Position int
	// SizeBytes and DoneBytes count NZB segment bytes (encoded size), so
	// progress survives a restart without knowing decoded sizes.
	SizeBytes int64
	DoneBytes int64
	// Speed is bytes per second over the last few seconds; 0 when the job
	// is not downloading.
	Speed int64
	// ETA is set only for the downloading job; nil when unknown.
	ETA *time.Duration
	// StageProgress (0 to 1) is set in the post-processing states and nil
	// otherwise.
	StageProgress   *float64
	MissingArticles int
	TotalArticles   int
	Source          store.Source
	AddedAt         time.Time
	// PausedReason is a plain sentence why the engine paused the job on
	// its own because its files changed on disk (distrust); "" for a job
	// the user paused or one that is not paused. Resuming clears it. It
	// is kept in memory only.
	PausedReason string
}

// QueueView is the whole queue.
type QueueView struct {
	Jobs   []JobView
	Paused bool
	// Seq is the Event.Seq of the last event published before the
	// snapshot was taken (0 before the first event): every event up to it
	// is reflected in the snapshot and, while the engine runs, none after
	// it is. A client that has already applied an event with a higher Seq
	// drops the snapshot.
	Seq uint64
}

// FileView is one file of a job.
type FileView struct {
	Name      string
	SizeBytes int64
	DoneBytes int64
	// Kind is nzb.Kind.String().
	Kind     string
	HeldBack bool
}

// JobDetailView is the detail of one job, the engine's form of JobDetail
// in docs/api.md.
type JobDetailView struct {
	Job JobView
	// Files are in NZB order.
	Files []FileView
	// Servers carry the server name; usage of deleted servers has the id
	// as name.
	Servers       []ServerUsageView
	Stages        []store.StageTiming
	Log           []store.LogEntry
	OutputPath    string
	FailureReason string
	FailureOutput string
	// RetryStages are the retries that can help a failed job, in the
	// order download, repair, extract (RetryStages); empty otherwise.
	RetryStages []RetryStage
}

// ServerUsageView is what one server delivered for one job.
type ServerUsageView struct {
	ServerID   string
	ServerName string
	Articles   int
	Bytes      int64
}

// WarningKind is the kind of a status bar warning, as in docs/api.md.
type WarningKind string

// Status warnings.
const (
	WarnNoServer          WarningKind = "no-server"
	WarnServerLoginFailed WarningKind = "server-login-failed"
	WarnServerUnreachable WarningKind = "server-unreachable"
	// WarnServerQuotaLow: less than 10 % of a server's block is left
	// (docs/block-accounts.md). WarnServerQuotaUsedUp: the block is used
	// up and the server's runner stopped. Both carry ServerID.
	WarnServerQuotaLow    WarningKind = "server-quota-low"
	WarnServerQuotaUsedUp WarningKind = "server-quota-used-up"
	WarnDiskLow           WarningKind = "disk-low"
	WarnDiskFull          WarningKind = "disk-full"
	// WarnJobPaused: the engine paused a job on its own because its files
	// changed on disk. One per such job, with JobID set.
	WarnJobPaused WarningKind = "job-paused"
)

// Warning is one status bar warning.
type Warning struct {
	Kind WarningKind
	// Message is plain language for the status bar, for example
	// `Eweka rejected the login. Check the username and password.`
	Message string
	// ServerID is set for server warnings.
	ServerID string
	// JobID is set for WarnJobPaused.
	JobID string
}

// StatusView is the global status, the engine's form of Status in
// docs/api.md.
type StatusView struct {
	Speed          int64
	Paused         bool
	SpeedLimit     int64
	JobsActive     int
	QueueLeftBytes int64
	ETA            *time.Duration
	// JobsActive counts the jobs in an active state (downloading through
	// cleaning); QueueLeftBytes is what is left to download of every job
	// in the queue, paused ones included.
	// CurrentStage is the state of the first job in queue order that is
	// in an active state, "" when none is.
	CurrentStage store.JobState
	DownloadPath string
	// FreeBytes is the free space of DownloadPath, -1 when unknown (on
	// systems without syscall.Statfs). Below diskLowBytes the status
	// carries WarnDiskLow.
	FreeBytes int64
	Warnings  []Warning
	// SpeedHistory holds the last 60 one-second samples, oldest first.
	SpeedHistory []int64
}

// jobViewOf converts a stored job, without live values.
func jobViewOf(rec store.Job) JobView {
	return JobView{
		ID:              rec.ID,
		Name:            rec.Name,
		Category:        rec.Category,
		State:           rec.State,
		Position:        rec.Position,
		SizeBytes:       rec.SizeBytes,
		DoneBytes:       rec.DoneBytes,
		MissingArticles: rec.MissingArticles,
		TotalArticles:   rec.TotalArticles,
		Source:          rec.Source,
		AddedAt:         rec.AddedAt,
		PausedReason:    rec.PauseReason,
	}
}

// view returns the live view of a job. The caller holds Engine.mu.
func (j *job) view() JobView {
	v := jobViewOf(j.rec)
	v.PausedReason = j.pausedReason
	v.Speed = j.speed()
	v.StageProgress = j.stage()
	if j.rec.State == store.StateDownloading {
		v.ETA = eta(j.leftBytes(), v.Speed)
	}
	return v
}

// stage returns the progress of the running post-processing stage, nil
// when the job is not in one. The caller holds Engine.mu.
func (j *job) stage() *float64 {
	if !isPostState(j.rec.State) {
		return nil
	}
	p := math.Float64frombits(j.stageProgress.Load())
	return &p
}

// fileViews returns the live files of a job. The caller holds Engine.mu.
func (j *job) fileViews() []FileView {
	out := make([]FileView, len(j.files))
	for i, f := range j.files {
		out[i] = FileView{Name: f.name, SizeBytes: f.sizeBytes, DoneBytes: f.doneBytes, Kind: f.kind.String(), HeldBack: f.heldBack}
	}
	return out
}

// fileViewsOf converts stored files of a job that is not in memory. The
// segment sizes are in the NZB, so DoneBytes is estimated from the share
// of done bits; a finished job has no bitmaps left and counts complete
// files as done.
func fileViewsOf(files []store.JobFile) []FileView {
	out := make([]FileView, len(files))
	for i, f := range files {
		v := FileView{Name: f.Name, SizeBytes: f.SizeBytes, Kind: f.Kind, HeldBack: f.HeldBack}
		switch {
		case f.Done != nil && f.Segments > 0:
			v.DoneBytes = f.SizeBytes * int64(f.Done.Count()) / int64(f.Segments)
		case f.Complete:
			v.DoneBytes = f.SizeBytes
		}
		out[i] = v
	}
	return out
}

// usageViews names the per-server usage, ordered by server id. Usage of a
// deleted server carries its id as name.
func usageViews(usage []store.ServerUsage, servers []store.Server) []ServerUsageView {
	names := make(map[string]string, len(servers))
	for _, s := range servers {
		names[s.ID] = s.Name
	}
	out := make([]ServerUsageView, 0, len(usage))
	for _, u := range usage {
		if u.Articles == 0 && u.Bytes == 0 {
			continue // the server only missed articles (Missing)
		}
		name, ok := names[u.ServerID]
		if !ok {
			name = u.ServerID
		}
		out = append(out, ServerUsageView{ServerID: u.ServerID, ServerName: name, Articles: u.Articles, Bytes: u.Bytes})
	}
	slices.SortFunc(out, func(a, b ServerUsageView) int { return cmp.Compare(a.ServerID, b.ServerID) })
	return out
}

// withDeltas adds the usage a running job has not saved yet to the stored
// totals.
func withDeltas(stored []store.ServerUsage, deltas map[string]*store.ServerUsage) []store.ServerUsage {
	out := slices.Clone(stored)
	for _, d := range deltas {
		i := slices.IndexFunc(out, func(u store.ServerUsage) bool { return u.ServerID == d.ServerID })
		if i < 0 {
			out = append(out, *d)
			continue
		}
		out[i].Articles += d.Articles
		out[i].Bytes += d.Bytes
	}
	return out
}
