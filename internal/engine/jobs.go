package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"downstream/internal/nntp"
	"downstream/internal/nzb"
	"downstream/internal/postproc"
	"downstream/internal/store"
)

// errJobGone means the job of a task left the queue before the task
// started.
var errJobGone = errors.New("engine: job left the queue")

// job is a job in the queue while the engine runs. Its fields are guarded
// by Engine.mu unless noted.
type job struct {
	// rec mirrors the stored job; the engine keeps it current.
	rec      store.Job
	files    []*jobFile
	hasIndex bool // the job has a par2 index file
	// ctx is cancelled when the job leaves the queue; fetches for the job
	// run under it.
	ctx    context.Context
	cancel context.CancelFunc
	// writers counts the workers that fetch or write for the job. It is
	// incremented under Engine.mu while the job is in the queue only.
	writers sync.WaitGroup
	// root is the job directory, opened on the first write.
	root *os.Root
	// usage holds the per-server deliveries since the last checkpoint.
	usage map[string]*store.ServerUsage
	// received counts the body bytes fetched for the job since Run
	// started.
	received int64
	meter    *meter
	// reported is what the last job.updated carried.
	reported progressMark
	// failure is set once the job is failing (see failJob): it gets no
	// more leases.
	failure string
	// finishPending: FinishJob failed; the flusher retries it.
	finishPending bool
	// doneReported: the scheduler reported JobDone before every file was
	// recorded as complete, or while the job was held; the job is
	// finished once both are over.
	doneReported bool
	// holds counts the holds on the job (DeleteJob, ResumeJob; see hold):
	// while it is above 0 the job gets no leases and stays out of
	// checkpoints.
	holds int
	// untrusted: data of the job on disk may not match its done bits. The
	// job is paused and stays out of checkpoints until ResumeJob has reset
	// its files (distrust).
	untrusted bool
	// pausedReason is why the engine paused the job on its own, "" for a
	// job it did not pause. folderGone tells the case it is: the job
	// directory was removed from the disk. Memory only; ResumeJob clears
	// both.
	pausedReason string
	folderGone   bool

	// postStart is set once the job's download is finished and its files
	// were found intact: the stage Process starts at. From then on the
	// job waits for or is in post-processing, has no bytes left, and is
	// not rechecked on disk; it leaves the queue through finishLocked
	// with its outcome (doc.go "Post-processing").
	postStart store.JobState
	// postCancel cancels the running Process of the job, and postDone is
	// closed when it returned; both are set only while it runs.
	postCancel context.CancelFunc
	postDone   chan struct{}
	// postStalled: Process ended without an outcome although it was not
	// cancelled, or could not be prepared; the flusher's next tick lets
	// the post-processing goroutine try again.
	postStalled bool
	// postStalls counts the stalls in a row, for logging.
	postStalls int
	// outcome is how post-processing ended; finishLocked saves it.
	outcome *postproc.Outcome
	// stageProgress holds the progress of the running stage as
	// math.Float64bits. Reporter.Progress sets it without Engine.mu.
	stageProgress atomic.Uint64
}

// progressMark is the progress a job.updated event showed.
type progressMark struct {
	done    int64
	missing int
	speed   int64
	stage   float64
}

// jobFile is one file of a job.
type jobFile struct {
	id        int64 // store.JobFile.ID
	name      string
	kind      nzb.Kind
	segments  []nzb.Segment
	sizeBytes int64
	knownSize int64 // decoded size saved by an earlier run
	heldBack  bool
	complete  bool
	damaged   int
	missing   int   // segments missing on every server
	doneBytes int64 // NZB bytes of the done segments
	doneSegs  int   // done segments
	// untrusted: an fsync or close of the file failed, or the file was
	// found gone or replaced on disk; ResumeJob downloads it again
	// (distrust).
	untrusted bool
	// postOwned: the file was complete when post-processing asked for more
	// recovery blocks (needBlocks), or, after a restart, it is complete
	// and post-processing ran in the job's current run (loadJob; the
	// store does not tell the two apart, so a volume released and
	// completed before the restart counts too). Repair may have rewritten
	// or renamed it and nothing writes to it again, so intact leaves it
	// alone.
	postOwned bool
	// ident is the file as it was when this run last closed it, nil when
	// unknown; intact compares it with the file at the path.
	ident fs.FileInfo
	// writer is created on the first write.
	writer *fileWriter
}

// newJobID returns a random 32 character hex id, like the store's.
func newJobID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate job id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// jobName picks the job name: the requested one, the NZB's name meta,
// the caller's file name, the NZB's title meta, or the first file name
// (docs/api.md, Queue). Each candidate is cleaned (displayName); one that
// is empty then is skipped. The first file name is used raw only when it
// cleans to nothing.
func jobName(req AddRequest, doc *nzb.NZB) string {
	var meta string
	if v := doc.Meta["name"]; len(v) > 0 {
		meta = v[0]
	}
	for _, c := range []string{req.Name, meta, req.FileName, doc.Title()} {
		if n := displayName(c); n != "" {
			return n
		}
	}
	// Sanitized when the NZB was parsed, so never empty; format
	// characters may be all it has.
	if n := displayName(doc.Files[0].Name); n != "" {
		return n
	}
	return doc.Files[0].Name
}

// displayName cleans an untrusted name for display, as the api does for
// upload names (docs/api.md): control, format (bidi overrides,
// zero-width) and line or paragraph separator characters are removed,
// the rest is cut to maxNameBytes at a UTF-8 boundary and trimmed.
// jobDirName sanitizes it again for the folder name.
func displayName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(cutUTF8(s, maxNameBytes))
}

// Name limits, as in nzb.SanitizeFileName: most file systems allow 255
// bytes per name, and an extension of up to 32 bytes is kept when a name
// is shortened.
const (
	maxNameBytes = 255
	maxExtBytes  = 32
)

// jobDirName returns the job directory name: the sanitized name, cut so
// the result fits maxNameBytes, and the first 8 characters of the job id.
func jobDirName(name, id string) string {
	base, suffix := nzb.SanitizeFileName(name), "."+id[:8]
	return cutUTF8(base, maxNameBytes-len(suffix)) + suffix
}

// cutUTF8 returns s shortened to at most n bytes at a UTF-8 boundary.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// newJobFiles returns the files to store for a parsed NZB. par2 recovery
// volumes are held back when the job has a par2 index. Duplicate file
// names get a counter, so two files never share a path, also on a file
// system that ignores case.
func newJobFiles(doc *nzb.NZB) []store.NewJobFile {
	hasIndex := slices.ContainsFunc(doc.Files, func(f nzb.File) bool { return f.Kind == nzb.KindPar2Index })
	used := map[string]bool{}
	out := make([]store.NewJobFile, 0, len(doc.Files))
	for _, f := range doc.Files {
		out = append(out, store.NewJobFile{
			Name:      uniqueName(used, f.Name),
			Kind:      f.Kind.String(),
			Segments:  len(f.Segments),
			SizeBytes: f.Bytes(),
			HeldBack:  hasIndex && f.Kind == nzb.KindPar2Volume,
		})
	}
	return out
}

// uniqueName returns name, or name with a counter when it is taken
// regardless of case, and marks the result as used.
func uniqueName(used map[string]bool, name string) string {
	candidate := name
	for n := 2; used[strings.ToLower(candidate)]; n++ {
		candidate = withCounter(name, n)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

// withCounter puts ".n" before the extension of name (an extension of up
// to maxExtBytes; otherwise at the end) and shortens the rest so the
// result stays within maxNameBytes.
func withCounter(name string, n int) string {
	stem, ext := name, ""
	if i := strings.LastIndexByte(name, '.'); i > 0 && len(name)-i <= maxExtBytes {
		stem, ext = name[:i], name[i:]
	}
	suffix := fmt.Sprintf(".%d%s", n, ext)
	return cutUTF8(stem, maxNameBytes-len(suffix)) + suffix
}

// buildJob builds the in-memory job and its scheduler view from the stored
// job, its parsed NZB and its stored files with their bitmaps. The
// bitmaps go to the scheduler. ctx only provides values: the job's
// context is cancelled when the job leaves the queue.
func buildJob(ctx context.Context, rec store.Job, doc *nzb.NZB, files []store.JobFile) (*job, schedJob, error) {
	if len(files) != len(doc.Files) {
		return nil, schedJob{}, fmt.Errorf("job %s: %d stored files, the NZB has %d", rec.ID, len(files), len(doc.Files))
	}
	j := &job{rec: rec, usage: map[string]*store.ServerUsage{}, meter: newMeter(rateWindow)}
	sj := schedJob{ID: rec.ID, Paused: rec.State == store.StatePaused}
	j.rec.DoneBytes, j.rec.MissingArticles = 0, 0
	for i, sf := range files {
		df := doc.Files[i]
		if sf.Segments != len(df.Segments) {
			return nil, schedJob{}, fmt.Errorf("job %s, file %s: %d stored segments, the NZB has %d", rec.ID, sf.Name, sf.Segments, len(df.Segments))
		}
		f := &jobFile{
			id:        sf.ID,
			name:      sf.Name,
			kind:      df.Kind,
			segments:  df.Segments,
			sizeBytes: sf.SizeBytes,
			knownSize: sf.FileSize,
			heldBack:  sf.HeldBack,
			complete:  storedComplete(sf),
			damaged:   sf.Damaged,
		}
		for seg, s := range df.Segments {
			if sf.Done.Has(seg) {
				f.doneBytes += s.Bytes
				f.doneSegs++
			}
			if sf.Missing.Has(seg) {
				j.rec.MissingArticles++
				f.missing++
			}
		}
		j.rec.DoneBytes += f.doneBytes
		j.hasIndex = j.hasIndex || df.Kind == nzb.KindPar2Index
		j.files = append(j.files, f)
		sj.Files = append(sj.Files, schedFile{Segments: sf.Segments, HeldBack: sf.HeldBack, Done: sf.Done, Missing: sf.Missing})
	}
	j.ctx, j.cancel = jobContext(ctx)
	return j, sj, nil
}

// storedComplete reports whether every segment of a stored file is done
// or missing.
func storedComplete(sf store.JobFile) bool {
	for seg := range sf.Segments {
		if !sf.Done.Has(seg) && !sf.Missing.Has(seg) {
			return false
		}
	}
	return true
}

// jobContext returns the context of a job: it keeps the values of ctx but
// not its cancellation, because a job outlives the request that added it.
// The job's cancel function ends it when the job leaves the queue.
func jobContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(context.WithoutCancel(ctx))
}

// onLeave arranges for cancel to run when the job leaves the queue; see
// context.AfterFunc for the returned stop function.
func (j *job) onLeave(cancel context.CancelFunc) (stop func() bool) {
	return context.AfterFunc(j.ctx, cancel)
}

// downloaded reports whether every file that is not held back is
// complete. The caller holds Engine.mu.
func (j *job) downloaded() bool {
	for _, f := range j.files {
		if !f.heldBack && !f.complete {
			return false
		}
	}
	return true
}

// ending reports whether the job is failing or waiting for a FinishJob
// retry: it gets no more segments, and pause, resume and release do not
// apply. The caller holds Engine.mu.
func (j *job) ending() bool {
	return j.failure != "" || j.finishPending
}

// damaged reports whether a delivered segment of the job was damaged.
// The caller holds Engine.mu.
func (j *job) damaged() bool {
	return j.damagedSegments() > 0
}

// damagedSegments returns the delivered segments of the job whose data
// was damaged, over all its files. The caller holds Engine.mu.
func (j *job) damagedSegments() int {
	n := 0
	for _, f := range j.files {
		n += f.damaged
	}
	return n
}

// leftBytes returns the NZB bytes still to download, held-back files
// excluded; 0 once the job is in post-processing.
func (j *job) leftBytes() int64 {
	if j.postStart != "" {
		return 0
	}
	var n int64
	for _, f := range j.files {
		if !f.heldBack {
			n += f.sizeBytes - f.doneBytes
		}
	}
	return max(n, 0)
}

// usageOf returns the usage delta of a server, creating it.
func (j *job) usageOf(server string) *store.ServerUsage {
	u, ok := j.usage[server]
	if !ok {
		u = &store.ServerUsage{JobID: j.rec.ID, ServerID: server}
		j.usage[server] = u
	}
	return u
}

// enqueue adds a job at the end of the queue and to the scheduler. The
// caller holds e.mu.
func (e *Engine) enqueue(j *job, sj schedJob) {
	j.rec.Position = len(e.queue)
	e.jobs[j.rec.ID] = j
	e.queue = append(e.queue, j)
	e.sched.addJob(sj)
}

// unlink removes a job from the queue and the scheduler and cancels its
// fetches. Its files stay open; see closeFiles. Its unsaved usage moves to
// e.pendingUsage. The caller holds e.mu.
func (e *Engine) unlink(j *job) {
	// The job's unsaved usage was downloaded: the next checkpoint books it.
	for _, u := range j.usage {
		e.pendingUsage = append(e.pendingUsage, *u)
	}
	clear(j.usage)
	delete(e.jobs, j.rec.ID)
	e.queue = slices.DeleteFunc(e.queue, func(x *job) bool { return x == j })
	e.renumber()
	e.sched.removeJob(j.rec.ID)
	j.cancel()
}

// renumber gives the jobs the positions 0..n-1, as the store does. The
// caller holds e.mu.
func (e *Engine) renumber() {
	for i, j := range e.queue {
		j.rec.Position = i
	}
}

// closeFiles closes the files and the directory of a job that no worker
// writes to any more. They are opened again on the next write; each file
// keeps its size for that. A file that cannot be closed is marked
// untrusted. It returns the errors of closing. The caller holds e.mu.
func (e *Engine) closeFiles(j *job) error {
	var errs []error
	for _, f := range j.files {
		errs = append(errs, closeFile(f))
	}
	errs = append(errs, closeRoot(j))
	return errors.Join(errs...)
}

// closeFile closes the writer of one file and marks the file untrusted
// when that fails. The caller holds e.mu.
func closeFile(f *jobFile) error {
	w := detach(f)
	if w == nil {
		return nil
	}
	if err := w.close(); err != nil {
		f.untrusted = true
		return err
	}
	return nil
}

// detach takes the writer off a file and returns it, keeping the file's
// size and the identity of the open file for intact. The caller holds
// e.mu.
func detach(f *jobFile) *fileWriter {
	w := f.writer
	if w == nil {
		return nil
	}
	if size := w.size(); size > 0 {
		f.knownSize = size
	}
	if fi, ok := w.stat(); ok {
		f.ident = fi
	}
	f.writer = nil
	return w
}

// closeRoot closes the job directory of closeFiles. The caller holds e.mu.
func closeRoot(j *job) error {
	if j.root == nil {
		return nil
	}
	err := j.root.Close()
	j.root = nil
	if err != nil {
		return fmt.Errorf("close job directory: %w", err)
	}
	return nil
}

// logClose logs the errors of closing the files of a job that leaves the
// queue: nothing is saved for its files any more.
func (e *Engine) logClose(j *job, err error) {
	if err != nil {
		e.log.Error("close files", "job", j.rec.ID, "err", err)
	}
}

// jobPath returns the job directory. dir is the stored directory name,
// which the engine made from a sanitized name; it must stay one path
// element.
func jobPath(incomplete, dir string) (string, error) {
	if dir == "" || dir == "." || dir == ".." || dir != filepath.Base(dir) {
		return "", fmt.Errorf("job directory %q is not a plain name", dir)
	}
	return filepath.Join(incomplete, dir), nil
}

// lease is what a worker holds while it fetches and writes one segment.
type lease struct {
	job    *job
	file   *jobFile
	writer *fileWriter
}

// release ends the lease.
func (l *lease) release() { l.job.writers.Done() }

// acquire prepares a task: it moves the job to "downloading" on its first
// task and returns the file writer with the job's writer count taken. It
// returns errJobGone when the job left the queue, and the error of
// creating the job directory otherwise.
func (e *Engine) acquire(ctx context.Context, t task) (*lease, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	j, ok := e.jobs[t.Job]
	if !ok || j.ending() || j.holds > 0 {
		return nil, errJobGone
	}
	if t.FirstOfJob {
		e.startDownloading(ctx, j)
	}
	f := j.files[t.File]
	w, err := e.writerFor(j, f)
	if err != nil {
		return nil, err
	}
	j.writers.Add(1)
	return &lease{job: j, file: f, writer: w}, nil
}

// startDownloading moves a queued job to "downloading". The caller holds
// e.mu.
func (e *Engine) startDownloading(ctx context.Context, j *job) {
	if j.rec.State != store.StateQueued {
		return
	}
	ctx, cancel := detached(ctx)
	defer cancel()
	if err := e.deps.Store.SetJobState(ctx, j.rec.ID, store.StateDownloading, ""); err != nil {
		e.log.ErrorContext(ctx, "save job state", "job", j.rec.ID, "err", err)
		return
	}
	j.rec.State = store.StateDownloading
	if j.rec.StartedAt.IsZero() {
		j.rec.StartedAt = time.Now()
		if err := e.deps.Store.StartStage(ctx, j.rec.ID, store.StateDownloading, j.rec.StartedAt); err != nil {
			e.log.ErrorContext(ctx, "save job stage", "job", j.rec.ID, "err", err)
		}
	}
	e.publishJob(j)
}

// writerFor returns the writer of a file, creating the job directory and
// the writer on first use. The caller holds e.mu.
func (e *Engine) writerFor(j *job, f *jobFile) (*fileWriter, error) {
	if f.writer != nil && !f.writer.isClosed() {
		return f.writer, nil
	}
	if j.root == nil {
		root, err := e.openJobDir(j.rec.Dir)
		if err != nil {
			return nil, err
		}
		j.root = root
	}
	maxSize := fileSizeCap(f.segments)
	f.writer = newFileWriter(j.root, f.name, len(f.segments), maxSize, f.knownSize)
	// A file with done segments must still be the one they were written
	// to: never create it again under the old bits (doc.go "End of a
	// download").
	f.writer.mustExist = f.doneSegs > 0 && f.knownSize > 0
	if f.writer.mustExist {
		f.writer.ident = f.ident
	} else {
		// A file without done segments may be created anew: the identity
		// of an earlier one says nothing about it.
		f.ident = nil
	}
	return f.writer, nil
}

// fileSizeCap returns the largest decoded size a file may claim, from its
// NZB segments (sorted by number, numbers may have gaps): the highest
// number × the largest bytes value × 1.1 + 1 MiB, since decoded data is
// never larger than its yEnc encoding; or the highest number ×
// nntp.MaxBodySize when a segment has no bytes value. A bytes value is
// counted as at most nntp.MaxBodySize, so the product cannot overflow.
func fileSizeCap(segs []nzb.Segment) int64 {
	if len(segs) == 0 {
		return 0
	}
	highest := int64(segs[len(segs)-1].Number)
	var largest int64
	for _, s := range segs {
		if s.Bytes <= 0 {
			return highest * nntp.MaxBodySize
		}
		largest = max(largest, min(s.Bytes, nntp.MaxBodySize))
	}
	n := highest * largest
	return n + n/10 + 1<<20
}

// errJobDir marks an error of creating or opening the job directory itself,
// as opposed to the incomplete folder around it.
var errJobDir = errors.New("job directory")

// openJobDir creates the job directory inside the incomplete folder and
// opens it. The caller holds e.mu.
func (e *Engine) openJobDir(dir string) (*os.Root, error) {
	if _, err := jobPath(e.paths.Incomplete, dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(e.paths.Incomplete, dirMode); err != nil {
		return nil, fmt.Errorf("create %s: %w", e.paths.Incomplete, err)
	}
	parent, err := os.OpenRoot(e.paths.Incomplete)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", e.paths.Incomplete, err)
	}
	defer func() { _ = parent.Close() }()
	if err := parent.Mkdir(dir, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("create job directory %s: %w: %w", dir, errJobDir, err)
	}
	root, err := parent.OpenRoot(dir)
	if err != nil {
		// OpenRoot on a regular file fails without ENOTDIR; say it, so
		// nameError sees a job directory that is not one.
		if fi, serr := parent.Lstat(dir); serr == nil && !fi.IsDir() {
			err = fmt.Errorf("%w: %w", syscall.ENOTDIR, err)
		}
		return nil, fmt.Errorf("open job directory %s: %w: %w", dir, errJobDir, err)
	}
	return root, nil
}
