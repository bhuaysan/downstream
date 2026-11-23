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
	"time"
	"unicode/utf8"

	"downstream/internal/nntp"
	"downstream/internal/nzb"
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
}

// progressMark is the progress a job.updated event showed.
type progressMark struct {
	done    int64
	missing int
	speed   int64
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
	doneBytes int64 // NZB bytes of the done segments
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

// jobName picks the job name: the requested one, the NZB title, or the
// first file name.
func jobName(requested string, doc *nzb.NZB) string {
	if requested != "" {
		return requested
	}
	if title := strings.TrimSpace(doc.Title()); title != "" {
		return title
	}
	return doc.Files[0].Name
}

// maxDirName is the longest directory name most file systems allow.
const maxDirName = 255

// jobDirName returns the job directory name: the sanitized name, cut at
// a UTF-8 boundary so the result fits maxDirName, and the first 8
// characters of the job id.
func jobDirName(name, id string) string {
	base, suffix := nzb.SanitizeFileName(name), "."+id[:8]
	n := min(len(base), maxDirName-len(suffix))
	for n < len(base) && n > 0 && !utf8.RuneStart(base[n]) {
		n--
	}
	return base[:n] + suffix
}

// newJobFiles returns the files to store for a parsed NZB. par2 recovery
// volumes are held back when the job has a par2 index. Duplicate file
// names get a counter, so two files never share a path.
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

// uniqueName returns name, or name with a counter before its extension
// when it is taken, and marks the result as used.
func uniqueName(used map[string]bool, name string) string {
	candidate := name
	ext := filepath.Ext(name)
	for n := 2; used[candidate]; n++ {
		candidate = fmt.Sprintf("%s.%d%s", strings.TrimSuffix(name, ext), n, ext)
	}
	used[candidate] = true
	return candidate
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
			complete:  true,
			damaged:   sf.Damaged,
		}
		for seg, s := range df.Segments {
			if sf.Done.Has(seg) {
				f.doneBytes += s.Bytes
			}
			if sf.Missing.Has(seg) {
				j.rec.MissingArticles++
			}
			f.complete = f.complete && (sf.Done.Has(seg) || sf.Missing.Has(seg))
		}
		j.rec.DoneBytes += f.doneBytes
		j.hasIndex = j.hasIndex || df.Kind == nzb.KindPar2Index
		j.files = append(j.files, f)
		sj.Files = append(sj.Files, schedFile{Segments: sf.Segments, HeldBack: sf.HeldBack, Done: sf.Done, Missing: sf.Missing})
	}
	j.ctx, j.cancel = jobContext(ctx)
	return j, sj, nil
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

// leftBytes returns the NZB bytes still to download, held-back files
// excluded.
func (j *job) leftBytes() int64 {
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
// fetches. Its files stay open; see closeFiles. The caller holds e.mu.
func (e *Engine) unlink(j *job) {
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
// writes to any more. The caller holds e.mu.
func (e *Engine) closeFiles(j *job) {
	for _, f := range j.files {
		if f.writer == nil {
			continue
		}
		if err := f.writer.close(); err != nil {
			e.log.Error("close file", "job", j.rec.ID, "file", f.name, "err", err)
		}
	}
	if j.root != nil {
		if err := j.root.Close(); err != nil {
			e.log.Error("close job directory", "job", j.rec.ID, "err", err)
		}
		j.root = nil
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
	if !ok {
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
	if f.writer != nil {
		return f.writer, nil
	}
	if j.root == nil {
		root, err := e.openJobDir(j.rec.Dir)
		if err != nil {
			return nil, err
		}
		j.root = root
	}
	maxSize := fileSizeCap(f.sizeBytes, len(f.segments))
	f.writer = newFileWriter(j.root, f.name, len(f.segments), maxSize, f.knownSize)
	return f.writer, nil
}

// fileSizeCap returns the largest decoded size a file may claim. Decoded
// data is never larger than its yEnc encoding, so it is the NZB byte total
// with 10 % and 1 MiB of slack; without NZB sizes it is segments ×
// nntp.MaxBodySize, which also bounds the NZB total, so the sum cannot
// overflow.
func fileSizeCap(nzbBytes int64, segments int) int64 {
	limit := int64(segments) * nntp.MaxBodySize
	if nzbBytes <= 0 {
		return limit
	}
	n := min(nzbBytes, limit)
	return n + n/10 + 1<<20
}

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
		return nil, fmt.Errorf("create job directory %s: %w", dir, err)
	}
	root, err := parent.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open job directory %s: %w", dir, err)
	}
	return root, nil
}

// delivery is a segment a server delivered and the worker wrote.
type delivery struct {
	server  string
	bytes   int
	damaged bool
}

// settle records a result of the scheduler: the counters, then the end of
// the file and of the job when the result finished them. d is set for a
// delivered segment.
func (e *Engine) settle(ctx context.Context, t task, r result, d *delivery) {
	j, f := e.account(t, r, d)
	if j == nil {
		return
	}
	if r.FileDone {
		e.fileDone(ctx, j, f)
	}
	if r.JobDone {
		e.finishDownload(ctx, j)
	}
}

// settleMissed records the segments a server change marked missing.
func (e *Engine) settleMissed(ctx context.Context, m []missed) {
	for _, x := range m {
		e.settle(ctx, x.Task, x.Result, nil)
	}
}

// account updates the counters of a result. It returns nil when the job
// left the queue.
func (e *Engine) account(t task, r result, d *delivery) (*job, *jobFile) {
	e.mu.Lock()
	defer e.mu.Unlock()
	j, ok := e.jobs[t.Job]
	if !ok {
		return nil, nil
	}
	f := j.files[t.File]
	if d != nil {
		f.doneBytes += f.segments[t.Seg].Bytes
		j.rec.DoneBytes += f.segments[t.Seg].Bytes
		if d.damaged {
			f.damaged++
		}
		u := j.usageOf(d.server)
		u.Articles++
		u.Bytes += int64(d.bytes)
		j.received += int64(d.bytes)
		e.received += int64(d.bytes)
	}
	if r.Missing {
		j.rec.MissingArticles++
	}
	if r.FileDone {
		f.complete = true
		// The next checkpoint saves the flag even when the snapshot
		// that carried the last bit was taken before it was set.
		e.sched.markDirty([]fileProgress{{Job: t.Job, File: t.File}})
	}
	return j, f
}

// fileDone saves a checkpoint for a finished file and closes it (doc.go
// "Resume"; ROADMAP M2: fsync and close).
func (e *Engine) fileDone(ctx context.Context, j *job, f *jobFile) {
	ctx, cancel := detached(ctx)
	defer cancel()
	if err := e.checkpoint(ctx); err != nil {
		e.log.WarnContext(ctx, "checkpoint", "err", err)
	}
	e.mu.Lock()
	w := f.writer
	e.mu.Unlock()
	if w == nil {
		return // every segment was missing: nothing on disk
	}
	if match, checked := w.checkCRC(); checked && !match {
		e.log.WarnContext(ctx, "file crc32 does not match, par2 must repair it", "job", j.rec.ID, "file", f.name)
	}
	if err := w.close(); err != nil {
		e.log.ErrorContext(ctx, "close file", "job", j.rec.ID, "file", f.name, "err", err)
	}
}

// finishDownload ends a job whose download is finished (doc.go "End of a
// download"): completed when no segment is missing or a par2 index can
// repair, failed otherwise. It saves a checkpoint and the end of the job
// before it publishes job.removed and history.added.
func (e *Engine) finishDownload(ctx context.Context, j *job) {
	ctx, cancel := detached(ctx)
	defer cancel()
	if err := e.checkpoint(ctx); err != nil {
		e.log.WarnContext(ctx, "checkpoint", "err", err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.jobs[j.rec.ID] != j || !j.downloaded() {
		return // deleted meanwhile, or recovery volumes were released
	}
	h := e.historyOf(j, time.Now())
	if err := e.deps.Store.StartStage(ctx, j.rec.ID, h.Status, h.FinishedAt); err != nil {
		e.log.ErrorContext(ctx, "save job stage", "job", j.rec.ID, "err", err)
	}
	if err := e.deps.Store.FinishJob(ctx, h); err != nil {
		// The job stays in the queue with every bit saved; the next
		// start finishes it.
		e.log.ErrorContext(ctx, "finish job", "job", j.rec.ID, "err", err)
		return
	}
	e.unlink(j)
	e.closeFiles(j)
	e.events.publish(EventJobRemoved, JobRemoved{ID: j.rec.ID})
	e.events.publish(EventHistoryAdded, h)
	e.publishStatus()
	e.log.InfoContext(ctx, "download finished", "job", j.rec.ID, "name", j.rec.Name, "status", h.Status,
		"missing", j.rec.MissingArticles, "articles", j.rec.TotalArticles)
}

// historyOf returns the history entry of a job whose download finished at
// now. The caller holds e.mu.
func (e *Engine) historyOf(j *job, now time.Time) store.HistoryEntry {
	start := j.rec.StartedAt
	if start.IsZero() {
		start = j.rec.AddedAt
	}
	h := store.HistoryEntry{
		JobID:      j.rec.ID,
		Name:       j.rec.Name,
		Category:   j.rec.Category,
		Status:     store.StateCompleted,
		SizeBytes:  j.rec.SizeBytes,
		FinishedAt: now,
		Duration:   now.Sub(start),
	}
	// The files stay in the job directory until M3 moves them.
	if path, err := jobPath(e.paths.Incomplete, j.rec.Dir); err == nil {
		h.OutputPath = path
	}
	if j.rec.MissingArticles > 0 && !j.hasIndex {
		h.Status = store.StateFailed
		h.FailedStage = store.StateDownloading
		h.FailureReason = fmt.Sprintf("%d of %d articles are missing on every server, and there is no par2 file to repair them.",
			j.rec.MissingArticles, j.rec.TotalArticles)
	}
	return h
}
