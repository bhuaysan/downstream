package postproc

import (
	"context"
	"errors"
	"log/slog"

	"downstream/internal/nzb"
	"downstream/internal/store"
)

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
	// BadArticles counts the file's articles that were missing on every
	// server or arrived damaged. A file with bad articles that no
	// verified par2 set protects fails the job.
	BadArticles int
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
	// DamagedArticles counts the delivered articles whose data was damaged
	// (yEnc CRC mismatch). Like missing ones, they need par2.
	DamagedArticles int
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
	// freeSpace reports the free bytes of the file system of a folder;
	// tests replace it to reach the disk-space cap.
	freeSpace func(dir string) (int64, error)
}

// New returns a Processor. It logs a warning for each extraction tool
// older than the minimum version for safe link handling (outdatedTool);
// such a tool is still used.
func New(d Deps) *Processor {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	for _, st := range d.Tools.Status() {
		if minimum, old := outdatedTool(st); old {
			d.Logger.Warn("tool version below the minimum for safe link handling; update it",
				"tool", string(st.Name), "version", st.Version, "minimum", minimum)
		}
	}
	return &Processor{deps: d, freeSpace: freeSpace}
}

// Failure reasons (Outcome.FailureReason). They are plain language for
// the UI; Process also writes each one as an error line to the job log.
const (
	// reasonNoPar2 is the M2 reason (engine.historyOf): missing articles
	// and nothing to repair them with. Arguments: missing, total.
	reasonNoPar2 = "%d of %d articles are missing on every server, and there is no par2 file to repair them."
	// reasonDamagedNoPar2: damaged articles, none missing, and no par2
	// file. Argument: damaged.
	reasonDamagedNoPar2 = "%d articles arrived damaged, and there is no par2 file to repair them."
	// reasonPar2Missing: articles are missing or par2 says a repair is
	// needed, but par2 is not installed.
	reasonPar2Missing = "par2 is needed to repair this download, but it is not installed."
	// reasonNoBlocksLeft: par2 needs N more blocks and none are held
	// back (same text as engine.needBlocks). Argument: N.
	reasonNoBlocksLeft = "Repair failed: needs %d more recovery blocks, none left on any server."
	// reasonFewBlocksLeft: par2 needs N more blocks, fewer are held
	// back. Arguments: N, held back.
	reasonFewBlocksLeft = "Repair failed: needs %d more recovery blocks, only %d are left to download."
	// reasonBlocksUnknown: par2 needs more blocks without saying how
	// many, and none are held back.
	reasonBlocksUnknown = "Repair failed: par2 needs more recovery blocks, and none are left on any server."
	// reasonUnprotected: a file with bad articles that no par2 set
	// protects. Argument: the file name.
	reasonUnprotected = "%s has missing or damaged articles, and no par2 file protects it."
	// reasonUnprotectedMany: several such files. Arguments: the first
	// name (sorted), the number of the others.
	reasonUnprotectedMany = "%s and %d other files have missing or damaged articles, and no par2 file protects them."
	// reasonVerify: par2 verify exited with a code other than 0, 1, 2.
	// Argument: the code.
	reasonVerify = "Verify failed: par2 exited with code %d."
	// reasonRepair: par2 repair exited with a code other than 0, 2.
	// Argument: the code.
	reasonRepair = "Repair failed: par2 exited with code %d."
	// reasonUnsafePar2: ErrUnsafePar2.
	reasonUnsafePar2 = "The par2 files name files outside the download folder. The download was not repaired."
	// reasonArchiveTool: an archive set needs a tool that is not
	// installed. Arguments: "rar" or "7z or zip", the tool name.
	reasonArchiveTool = "This download has %s archives, but %s is not installed. Install it, restart Downstream and retry the extract."
	// reasonPassword is for ErrPasswordRequired when the job has no password.
	reasonPassword = "The archive needs a password."
	// reasonWrongPassword is for ErrPasswordRequired with a job password.
	reasonWrongPassword = "The archive password is wrong."
	// reasonTooLarge: ErrUnpackTooLarge while the ratio cap was the
	// smaller limit.
	reasonTooLarge = "The archive unpacks to more than 4 × the download size or to more than 100000 files. It was not extracted."
	// reasonNoSpace: ErrUnpackTooLarge while the free disk space was the
	// smaller limit.
	reasonNoSpace = "The archive needs more space than is free on the disk. It was not extracted."
	// reasonExtract: any other extraction failure. Arguments: the first
	// volume, the tool's last non-empty output line (or the error).
	reasonExtract = "Extracting %s failed: %s"
	// reasonMove: a failed move in cleaning. Arguments: the destination,
	// the error.
	reasonMove = "Moving the files to %s failed: %v"
)

// Process runs the stages from j.Start to the end (docs/postproc.md,
// "State machine"), calling r.Stage at the start of each one and writing
// the job log through Store.AppendLog. It returns when the job is
// completed, failed, needs more recovery blocks, or ctx is cancelled; a
// cancelled run kills the running tool, removes the partial _unpack
// folder (not during cleaning) and returns an Outcome with Status "".
//
// The contract in detail:
//
//   - Before any stage Process reads the category (Store.CategoryByName)
//     and CleanupAfterSuccess. An unknown category (store.ErrNotFound)
//     means folder "" and post-processing on, with a warn line. Any other
//     store error, and any error of r.Stage, returns Outcome{} (the engine
//     retries). An error of AppendLog is logged with slog and ignored.
//   - Start: StateVerifying (and StateRepairing, treated the same),
//     StateExtracting or StateCleaning. The stages from Start on are
//     entered in order: verifying, [repairing], extracting, cleaning.
//     verifying and extracting are always entered when they are reached,
//     even when there is nothing to do; repairing only when a repair runs.
//   - verifying: the par2 index files are the regular files in j.Dir
//     whose name nzb.Classify calls KindPar2Index (plus j.Files of that
//     kind that exist and are not held back). A set without an index on
//     disk is verified with its first recovery volume on disk instead.
//     Each index is verified with all other top-level regular files as
//     extra files. A data file of j.Files with BadArticles > 0 that no
//     par2 set protects (not a par2 Target, not tied by par2 to one
//     target: Par2Result.Matched) fails the job (reasonUnprotected,
//     reasonUnprotectedMany): right after the verify when every set is
//     complete, else after the repair (only the repair names a target
//     without any block left), in repairing. While there are no more
//     such files than incomplete targets no file accounts for, they are
//     taken for renamed copies and kept, with a warn line. Without any
//     per-file line from par2 the check is skipped with a warn line. With
//     missing or damaged articles, a set that has
//     held-back volumes but neither an index nor a volume on disk gets
//     NeedBlocks of its smallest held-back volume (0 when no name has a
//     block count), so the engine fetches one before anything is
//     verified; the same when par2 exits 4 for an index (no critical
//     data, a damaged index) and its set has volumes held back.
//     No index: MissingArticles > 0 fails (reasonNoPar2),
//     DamagedArticles > 0 fails (reasonDamagedNoPar2), else an info line
//     and go on. par2 not installed: missing or damaged articles fail
//     (reasonPar2Missing), else a warn line and go on.
//     Exit 0 for every index goes on to extracting; exit 1 for one goes
//     to repairing (those indexes); exit 2 asks for blocks (below); any
//     other code fails (reasonVerify) with the output as FailureOutput.
//     ErrUnsafePar2 fails (reasonUnsafePar2).
//   - Asking for blocks (verify or repair exit 2): N is the sum of
//     NeedBlocks of the indexes that exited 2. N > 0 and HeldBackBlocks
//     >= N: Outcome{Status: StateDownloading, NeedBlocks: N}. N unknown
//     (a NeedBlocks of -1) and HeldBackBlocks > 0: NeedBlocks 0 (all).
//     Otherwise the job fails (ErrNotEnoughBlocks): reasonBlocksUnknown
//     when N is unknown, reasonNoBlocksLeft when nothing is held back,
//     reasonFewBlocksLeft when some is.
//   - repairing: par2 repair per index that exited 1. Exit 0 goes on;
//     exit 2 asks for blocks; any other code fails (reasonRepair). The
//     "<name>.N" backups it returns are deleted in cleaning.
//   - extracting: a category with PostProcess off logs an info line and
//     goes on to cleaning without extracting. Otherwise a leftover
//     _unpack is removed, FindArchives runs on the top-level files
//     (skipped names and each volume group without its first volume give
//     a warn line), and no set gives the info line
//     "Nothing to extract." and goes on. A set whose tool is missing
//     fails before anything runs (reasonArchiveTool). _unpack is created
//     with Mkdir, each outer set is extracted into it, then sets found in
//     _unpack are extracted (nesting level 2, then 3) into a fresh
//     folder next to them whose contents are moved up next to the
//     archive; the nested volumes are deleted after success. A nested
//     set that fails is left as a file with a warn line and not tried
//     again, unless the disk is full (reasonNoSpace). Sets deeper
//     than MaxNesting stay as files with a warn line. After every Extract
//     checkTree runs on _unpack: each removed entry is a warn line, its
//     entries and bytes count for the caps. The limit of each Extract is
//     min(MaxUnpackRatio × SizeBytes − bytes in _unpack, free disk space).
//     ErrUnpackTooLarge fails (reasonTooLarge or reasonNoSpace),
//     ErrPasswordRequired fails (reasonPassword or reasonWrongPassword),
//     any other error fails (reasonExtract); a failed extracting removes
//     _unpack. Exit 1 of a tool is a warn line.
//   - cleaning: the destination is j.OutputPath when set (created again
//     when it is gone), else destination(CompletedDir, category folder,
//     Name) claimed with claimDest and saved with SetOutputPath before
//     anything moves. Junk is never moved: par2 backups (returned by
//     Repair, or "<name>.N" where <name> is a file of j.Files and the
//     name itself is not one), what is left of damaged files (BadArticles >
//     0) par2 tied to a target of a set repaired in this run, and, when post-processing is on and
//     CleanupAfterSuccess is set, par2 files and the volumes of the
//     extracted sets (the sets FindArchives finds at the top level when
//     _unpack exists). The content is moved with moveEntry: the entries
//     of _unpack and every other top-level entry. Then the job directory
//     is removed (the junk first, _unpack last). A failed move fails the
//     job (reasonMove). The result is Outcome{Status: StateCompleted,
//     OutputPath: dest} and the info line "Moved to <dest>".
//   - Job log: each stage writes an info line when it starts and when it
//     ends; a tool call adds a line with its command (passwords masked)
//     and one with the tail of its output (at most MaxOutput). A failure
//     writes the reason as an error line in the failed stage. Outcome of
//     a failure: Status StateFailed, FailedStage the stage, FailureReason
//     the reason, FailureOutput the failing tool's output tail (when a
//     tool failed). The password never appears in a log line, a reason
//     or FailureOutput.
//   - Cancellation: when ctx ends, Process returns Outcome{} as soon as
//     the running tool or move returns, after removing _unpack (unless it
//     is cleaning).
func (p *Processor) Process(ctx context.Context, j Job, r Reporter) Outcome {
	ru := &run{p: p, j: j, r: r}
	return ru.process(ctx)
}
