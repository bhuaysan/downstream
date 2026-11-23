package engine

import (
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
	// StageProgress is nil during the download; M3 sets it.
	StageProgress   *float64
	MissingArticles int
	TotalArticles   int
	Source          store.Source
	AddedAt         time.Time
}

// QueueView is the whole queue.
type QueueView struct {
	Jobs   []JobView
	Paused bool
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
	WarnDiskLow           WarningKind = "disk-low"
	WarnDiskFull          WarningKind = "disk-full"
)

// Warning is one status bar warning.
type Warning struct {
	Kind WarningKind
	// Message is plain language for the status bar, for example
	// `Eweka rejected the login. Check the username and password.`
	Message string
	// ServerID is set for server warnings.
	ServerID string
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
	// CurrentStage is the state of the job at the top of the queue, ""
	// when the queue is empty.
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
