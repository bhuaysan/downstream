package postproc

import (
	"context"
	"errors"
	"log/slog"

	"downstream/internal/nzb"
	"downstream/internal/store"
)

// errNotImplemented marks the API stubs until M3 implements them.
var errNotImplemented = errors.New("postproc: not implemented")

// Sentinel errors of the stages. Process turns them into a plain
// FailureReason; tests check them with errors.Is.
var (
	// ErrToolMissing means the stage needs a tool that is not installed.
	ErrToolMissing = errors.New("postproc: tool not installed")
	// ErrPasswordRequired means an archive is encrypted and the job has
	// no password, or the password is wrong.
	ErrPasswordRequired = errors.New("postproc: archive needs a password")
	// ErrUnpackTooLarge means an archive set unpacks to more than the
	// size cap (MaxUnpackRatio × job size, and the free disk space) or to
	// more than MaxEntries entries.
	ErrUnpackTooLarge = errors.New("postproc: archive unpacks beyond the cap")
	// ErrNotEnoughBlocks means par2 needs more recovery blocks than the
	// job has held back.
	ErrNotEnoughBlocks = errors.New("postproc: not enough recovery blocks")
)

// Limits for extraction (docs/postproc.md, "Extraction").
const (
	// MaxUnpackRatio caps the unpacked size of a job at this multiple of
	// its download size.
	MaxUnpackRatio = 4
	// MaxEntries caps the number of extracted entries per job.
	MaxEntries = 100_000
	// MaxNesting is the deepest archive level that is extracted; the
	// outer archive is level 1.
	MaxNesting = 3
	// MaxOutput is how much of a tool's output is kept per call (the
	// tail), for the job log and Outcome.FailureOutput.
	MaxOutput = 64 << 10
	// UnpackDir is the folder in the job directory that archives are
	// extracted into.
	UnpackDir = "_unpack"
)

// Reporter is what Process needs from the engine. The engine implements
// it.
type Reporter interface {
	// Stage records that the job entered stage (verifying, repairing,
	// extracting, cleaning): the engine saves it with SetJobState and
	// StartStage and publishes job.updated. An error stops Process, which
	// returns an Outcome with Status "".
	Stage(ctx context.Context, jobID string, stage store.JobState) error
	// Progress sets the stage progress (0 to 1) shown in Job.stageProgress.
	// The engine publishes it with its next job.updated; it must not
	// block.
	Progress(jobID string, fraction float64)
}

// Store is what Process needs from the store. *store.Store implements
// it.
type Store interface {
	AppendLog(ctx context.Context, jobID string, e store.LogEntry) error
	CategoryByName(ctx context.Context, name string) (store.Category, error)
	CleanupAfterSuccess(ctx context.Context) (bool, error)
	SetOutputPath(ctx context.Context, jobID, path string) error
}

// File is one file of the job's NZB as it was saved in the job
// directory.
type File struct {
	Name string
	Kind nzb.Kind
	// HeldBack: a par2 recovery volume that was never downloaded.
	HeldBack bool
}

// Job is a job whose download is finished, as the engine hands it to
// Process.
type Job struct {
	ID   string
	Name string
	// Dir is the absolute job directory under the incomplete path.
	Dir string
	// CompletedDir is the effective completed path (the engine's default
	// when the setting is empty).
	CompletedDir string
	// Category is the category name; Process reads its folder and
	// postProcess flag through Store.CategoryByName.
	Category string
	// Password is the job's archive password, "" for none. It never
	// appears in a log line.
	Password string
	// SizeBytes is the job's download size, the base of the unpack cap.
	SizeBytes       int64
	MissingArticles int
	TotalArticles   int
	Files           []File
	// HeldBackBlocks is the sum of the recovery blocks of the held-back
	// volumes (from their .volNN+MM.par2 names).
	HeldBackBlocks int
	// Start is the stage to start at: StateVerifying (a new run, a
	// retried download or repair), StateExtracting (a retried extract)
	// or StateCleaning (cleaning was interrupted).
	Start store.JobState
	// OutputPath is the stored destination when Start is StateCleaning
	// and cleaning had chosen one; "" otherwise.
	OutputPath string
}

// Outcome is how Process ended.
type Outcome struct {
	// Status is StateCompleted, StateFailed, StateDownloading (fetch
	// NeedBlocks more recovery blocks, then call Process again) or ""
	// when ctx was cancelled or Reporter.Stage failed; the engine then
	// leaves the job's state as it is.
	Status     store.JobState
	NeedBlocks int
	// OutputPath is the destination folder of a completed job.
	OutputPath string
	// FailedStage, FailureReason and FailureOutput are set for a failed
	// job. FailureReason is plain language for the UI; FailureOutput is
	// the tail of the failing tool's output (at most MaxOutput bytes).
	FailedStage   store.JobState
	FailureReason string
	FailureOutput string
}

// Deps are the Processor's dependencies.
type Deps struct {
	Store  Store
	Tools  *Tools
	Logger *slog.Logger
}

// Processor runs post-processing. It is safe for concurrent use, but the
// engine runs one job at a time.
type Processor struct {
	deps Deps
}

// New returns a Processor.
func New(d Deps) *Processor {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	return &Processor{deps: d}
}

// Process runs the stages from j.Start to the end (docs/postproc.md,
// "State machine"), calling r.Stage at the start of each one and writing
// the job log through Store.AppendLog. It returns when the job is
// completed, failed, needs more recovery blocks, or ctx is cancelled; a
// cancelled run kills the running tool, removes the partial _unpack
// folder (not during cleaning) and returns an Outcome with Status "".
func (p *Processor) Process(ctx context.Context, j Job, r Reporter) Outcome {
	_, _, _ = ctx, j, r
	// The stubs of the unexported helpers are referenced here until
	// Process uses them, so the unused linter accepts the contract.
	_, _, _, _ = parseNeedBlocks, checkTree, maskPassword, destination
	_, _ = claimDest, moveEntry
	return Outcome{Status: store.StateFailed, FailureReason: errNotImplemented.Error()}
}
