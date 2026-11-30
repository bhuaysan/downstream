package engine

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	"downstream/internal/store"
)

// errSchedClosed is returned by sched.next after close.
var errSchedClosed = errors.New("engine: scheduler closed")

// sched is the scheduler: the queue order, the per-file bitmaps, the
// segments in flight and the failover queues, all behind one mutex. It has
// no goroutine; workers call next and report each result with exactly one
// of complete, miss or requeue.
//
// Fresh segments are not queued up front. When a worker of the best tier
// that has a usable server asks for work and that tier's failover queue
// holds nothing for it, sched takes the next segment in queue order: jobs
// by position, skipping paused jobs; files in NZB order, skipping held
// back files; segments by index, skipping done, missing and in-flight
// ones. When the first job has nothing left to hand out, the next job's
// segments follow, so there is no gap between two jobs.
//
// Workers of lower tiers only get segments from their tier's failover
// queue. A failover queue is FIFO, and a worker takes the first segment
// whose tried set does not contain its server.
//
// A segment that is not fresh and not in flight is pending: it sits in the
// failover queue of a tier (keyed by priority) or, when no usable server
// is left for it, in the parked list. Every server change re-checks the
// pending segments (replan).
type sched struct {
	mu sync.Mutex
	// wake is closed and replaced to wake every waiting worker.
	wake    chan struct{}
	closed  bool
	paused  bool
	servers map[string]*serverEntry
	// tiers are the distinct server priorities, ascending.
	tiers  []int
	jobs   []*queuedJob // queue order
	byID   map[string]*queuedJob
	queues map[int]*failoverQueue // by tier priority
	parked []*pending
}

// serverState is the state of a server in the scheduler; see the package
// doc, "Failover".
type serverState int

const (
	// serverUsable: the server gets segments.
	serverUsable serverState = iota
	// serverUnreachable: temporarily down. It gets no segments but stays
	// a candidate for every segment it has not tried.
	serverUnreachable
	// serverFailed: login rejected or service refused. It is not a
	// candidate.
	serverFailed
)

// missed is a waiting segment that a server change left without a
// candidate. The scheduler has already set its missing bit; the caller
// records it like a Missing result of miss.
type missed struct {
	Task   task
	Result result
}

// schedServer is a server as the scheduler sees it.
type schedServer struct {
	ID       string
	Priority int
}

// schedJob is a job as the scheduler sees it. The bitmaps are owned by
// the scheduler from addJob on; snapshot returns copies.
type schedJob struct {
	ID     string
	Paused bool
	Files  []schedFile
}

// schedFile is one file of a schedJob.
type schedFile struct {
	Segments int
	HeldBack bool
	Done     store.Bitmap
	Missing  store.Bitmap
}

// task is one segment handed to a worker.
type task struct {
	Job  string
	File int
	Seg  int
	// FirstOfJob is set on the first task handed out for a job since it
	// was added or resumed; the worker then moves the job to
	// "downloading".
	FirstOfJob bool
	// tried holds the servers that missed this segment.
	tried []string
	// tier is the priority of the tier the task was handed out in; requeue
	// returns the segment there.
	tier int
	// articleErrs counts per server the article errors it reported for
	// this segment (sched.retry). It is shared with the pending entry and
	// never changed in place.
	articleErrs []articleErr
}

// articleErr is the number of article errors one server reported for one
// segment.
type articleErr struct {
	server string
	n      int
}

// retriesBy returns the article errors server reported for the segment.
func (t task) retriesBy(server string) int {
	for _, a := range t.articleErrs {
		if a.server == server {
			return a.n
		}
	}
	return 0
}

// withRetry returns a copy of errs with server's count set to n.
func withRetry(errs []articleErr, server string, n int) []articleErr {
	out := make([]articleErr, 0, len(errs)+1)
	for _, a := range errs {
		if a.server != server {
			out = append(out, a)
		}
	}
	return append(out, articleErr{server: server, n: n})
}

// result tells the caller what a reported result finished.
type result struct {
	// Missing: the segment was marked missing (miss only).
	Missing bool
	// FileDone: every segment of the file is now done or missing.
	FileDone bool
	// JobDone: every file of the job that is not held back is done, and
	// no segment of the job is in flight.
	JobDone bool
}

// fileProgress is one dirty file in a snapshot.
type fileProgress struct {
	Job     string
	File    int
	Done    store.Bitmap
	Missing store.Bitmap
}

// serverEntry is the scheduler's view of one server.
type serverEntry struct {
	priority int
	state    serverState
}

// queuedJob is the scheduler's state of one job.
type queuedJob struct {
	id     string
	paused bool
	// first: the next task of the job carries FirstOfJob.
	first bool
	files []*queuedFile
	// fileCursor: no file below it has a fresh segment to hand out.
	fileCursor int
	inflight   int
}

// queuedFile is the scheduler's state of one file.
type queuedFile struct {
	segments int
	heldBack bool
	done     store.Bitmap
	missing  store.Bitmap
	// busy marks segments in flight or pending.
	busy store.Bitmap
	// cursor: every segment below it is done, missing or busy.
	cursor int
	// left counts the segments that are neither done nor missing.
	left  int
	dirty bool
}

// fresh reports whether segment seg can be handed out from the bitmaps.
func (f *queuedFile) fresh(seg int) bool {
	return !f.done.Has(seg) && !f.missing.Has(seg) && !f.busy.Has(seg)
}

// pending is a segment that waits in a failover queue or the parked list.
type pending struct {
	job   *queuedJob
	file  int
	seg   int
	tried []string
	// articleErrs: see task.
	articleErrs []articleErr
	// dead marks a segment taken from or dropped out of a failover queue.
	dead bool
}

// newSched returns an empty, unpaused scheduler without servers.
func newSched() *sched {
	return &sched{
		wake:    make(chan struct{}),
		servers: map[string]*serverEntry{},
		byID:    map[string]*queuedJob{},
		queues:  map[int]*failoverQueue{},
	}
}

// setServers replaces the server list with the enabled servers. New
// servers start usable; servers that stay keep their state. Removed
// servers are no longer candidates; tried sets may keep naming them. It
// returns the waiting segments that the change left without a candidate
// (see the package doc), already marked missing.
func (s *sched) setServers(servers []schedServer) []missed {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]*serverEntry, len(servers))
	for _, sv := range servers {
		state := serverUsable
		if old, ok := s.servers[sv.ID]; ok {
			state = old.state
		}
		next[sv.ID] = &serverEntry{priority: sv.Priority, state: state}
	}
	s.servers = next
	s.tiers = s.tiers[:0]
	for _, sv := range next {
		if !slices.Contains(s.tiers, sv.priority) {
			s.tiers = append(s.tiers, sv.priority)
		}
	}
	slices.Sort(s.tiers)
	return s.replan()
}

// setServerState changes the state of one server and wakes the workers.
// Queued failover segments whose tier has no usable candidate left move on
// to the next tier that has one; segments whose remaining candidates are
// all unreachable wait in place. Any change returns the waiting segments
// that are left without a candidate while at least one server is usable
// or unreachable, already marked missing: after a change to serverFailed,
// and also when a server comes back after all servers had failed and the
// only returning servers already tried those segments. Several returned
// segments are recorded one after another, so only the last one of a job
// can carry JobDone. While no server is usable or unreachable nothing is
// marked missing and next blocks for every server. Unknown ids are
// ignored.
func (s *sched) setServerState(id string, state serverState) []missed {
	s.mu.Lock()
	defer s.mu.Unlock()
	sv, ok := s.servers[id]
	if !ok {
		return nil
	}
	sv.state = state
	return s.replan()
}

// addJob appends a job at the end of the queue order.
func (s *sched) addJob(j schedJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[j.ID]; ok {
		return
	}
	q := &queuedJob{id: j.ID, paused: j.Paused, first: true}
	for _, f := range j.Files {
		qf := &queuedFile{
			segments: f.Segments,
			heldBack: f.HeldBack,
			done:     fitBitmap(f.Done, f.Segments),
			missing:  fitBitmap(f.Missing, f.Segments),
			busy:     store.NewBitmap(f.Segments),
		}
		for seg := range f.Segments {
			if !qf.done.Has(seg) && !qf.missing.Has(seg) {
				qf.left++
			}
		}
		q.files = append(q.files, qf)
	}
	s.jobs = append(s.jobs, q)
	s.byID[j.ID] = q
	s.broadcast()
}

// fitBitmap returns b when it has room for n bits, else a copy that has.
func fitBitmap(b store.Bitmap, n int) store.Bitmap {
	want := len(store.NewBitmap(n))
	if len(b) >= want {
		return b
	}
	out := store.NewBitmap(n)
	copy(out, b)
	return out
}

// removeJob drops a job, its queued failover segments and its bitmaps.
// Results reported later for its tasks are ignored and return a zero
// result.
func (s *sched) removeJob(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.byID[id]
	if !ok {
		return
	}
	delete(s.byID, id)
	s.jobs = slices.DeleteFunc(s.jobs, func(x *queuedJob) bool { return x == j })
	s.dropPending(j)
	s.broadcast()
}

// setJobPaused pauses or resumes one job. Pausing drops the job's queued
// failover segments (they are handed out again from the bitmaps on
// resume); tasks in flight still report normally. Resuming sets
// FirstOfJob on the next task of the job.
func (s *sched) setJobPaused(id string, paused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.byID[id]
	if !ok || j.paused == paused {
		return
	}
	j.paused = paused
	if paused {
		s.dropPending(j)
	} else {
		j.first = true
	}
	s.broadcast()
}

// moveJob moves a job to position pos in the queue order (clamped).
func (s *sched) moveJob(id string, pos int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.byID[id]
	if !ok {
		return
	}
	s.jobs = slices.DeleteFunc(s.jobs, func(x *queuedJob) bool { return x == j })
	s.jobs = slices.Insert(s.jobs, min(max(pos, 0), len(s.jobs)), j)
	s.broadcast()
}

// release makes a held-back file of a job schedulable.
func (s *sched) release(id string, file int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.byID[id]
	if !ok || file < 0 || file >= len(j.files) {
		return
	}
	j.files[file].heldBack = false
	j.fileCursor = min(j.fileCursor, file)
	s.broadcast()
}

// resetFile clears the done bits of a file whose data was lost on disk,
// so its segments are handed out again, and returns how many it cleared.
// Missing bits stay; segments in flight stay busy and report normally.
func (s *sched) resetFile(id string, file int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.byID[id]
	if !ok || file < 0 || file >= len(j.files) {
		return 0
	}
	f := j.files[file]
	cleared := 0
	for seg := range f.segments {
		if f.done.Has(seg) {
			f.done.Clear(seg)
			f.left++
			cleared++
		}
	}
	if cleared > 0 {
		f.cursor = 0
		j.fileCursor = min(j.fileCursor, file)
		f.dirty = true
		s.broadcast()
	}
	return cleared
}

// setPaused pauses or resumes all hand-outs. Tasks in flight still report
// normally.
func (s *sched) setPaused(paused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = paused
	s.broadcast()
}

// next blocks until there is a task for server id (only usable servers
// get tasks), and returns it. It
// returns ctx.Err() when ctx is done and errSchedClosed after close. It
// never polls: complete, miss, requeue, and every change of servers,
// jobs or pause state wake the waiting workers.
func (s *sched) next(ctx context.Context, server string) (task, error) {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return task{}, errSchedClosed
		}
		if err := ctx.Err(); err != nil {
			s.mu.Unlock()
			return task{}, err
		}
		if t, ok := s.take(server); ok {
			s.mu.Unlock()
			return t, nil
		}
		wake := s.wake
		s.mu.Unlock()

		select {
		case <-ctx.Done():
			return task{}, ctx.Err()
		case <-wake:
		}
	}
}

// take hands out the next task for server, if there is one: first from
// the server's failover queue, then, for the best usable tier, a fresh
// segment. The caller holds s.mu.
func (s *sched) take(server string) (task, bool) {
	sv, ok := s.servers[server]
	if s.paused || !ok || sv.state != serverUsable {
		return task{}, false
	}
	if q, ok := s.queues[sv.priority]; ok {
		if p, ok := q.take(server); ok {
			return s.handOut(p, sv.priority), true
		}
	}
	if best, ok := s.firstUsableTier(nil); !ok || best != sv.priority {
		return task{}, false
	}
	return s.takeFresh(sv.priority)
}

// takeFresh hands out the next fresh segment in queue order. The caller
// holds s.mu.
func (s *sched) takeFresh(tier int) (task, bool) {
	for _, j := range s.jobs {
		if j.paused {
			continue
		}
		for fi := j.fileCursor; fi < len(j.files); fi++ {
			f := j.files[fi]
			if !f.heldBack {
				for f.cursor < f.segments && !f.fresh(f.cursor) {
					f.cursor++
				}
				if f.cursor < f.segments {
					seg := f.cursor
					f.busy.Set(seg)
					f.cursor++
					return s.handOut(&pending{job: j, file: fi, seg: seg}, tier), true
				}
			}
			if fi == j.fileCursor {
				j.fileCursor++
			}
		}
	}
	return task{}, false
}

// handOut counts a segment as in flight and returns its task. The caller
// holds s.mu and has set the segment's busy bit.
func (s *sched) handOut(p *pending, tier int) task {
	j := p.job
	j.inflight++
	t := task{
		Job: j.id, File: p.file, Seg: p.seg, FirstOfJob: j.first, tried: p.tried, tier: tier,
		articleErrs: p.articleErrs,
	}
	j.first = false
	return t
}

// complete records that a segment was fetched and written (damaged parts
// included): it sets the done bit and marks the file dirty.
//
// It wakes nobody: a finished segment never makes work available.
func (s *sched) complete(t task) result {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, f, ok := s.lookup(t)
	if !ok {
		return result{}
	}
	j.inflight--
	f.busy.Clear(t.Seg)
	if !f.done.Has(t.Seg) && !f.missing.Has(t.Seg) {
		f.left--
	}
	f.done.Set(t.Seg)
	f.dirty = true
	return s.resultOf(j, f, false)
}

// miss records that server did not have the segment (430 or unusable
// yEnc). It adds server to the tried set and queues the segment for a
// usable candidate of the same tier, else for the next tier with a usable
// candidate; only when every remaining candidate is unreachable does the
// segment wait for them. With no
// candidate left it sets the missing bit, marks the file dirty and
// reports Missing, unless no server is usable or unreachable at all: then
// the segment waits and the result is zero.
//
// The segment goes to the first tier, by priority, that has a usable
// candidate; tiers before the missing server's own have normally tried it
// already. Segments of a paused job that still have a candidate are
// dropped, as setJobPaused does.
func (s *sched) miss(t task, server string) result {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, _, ok := s.lookup(t)
	if !ok {
		return result{}
	}
	j.inflight--
	tried := t.tried
	if !slices.Contains(tried, server) {
		tried = append(slices.Clip(tried), server)
	}
	r, _ := s.place(&pending{job: j, file: t.File, seg: t.Seg, tried: tried, articleErrs: t.articleErrs})
	s.broadcast()
	return r
}

// requeue returns a segment unchanged, without a tried mark, to the front
// of the failover queue of the tier it was handed out in: for cancelled
// fetches and transient server errors. If that tier has no usable
// candidate left (its server went unreachable meanwhile), the segment
// moves on to the next tier with a usable candidate, still without a
// tried mark. requeue never marks a segment missing: with no usable
// candidate anywhere it waits, and the next setServers or setServerState
// call re-checks it and returns it in missed if it has no candidate left.
// Segments of removed or paused jobs are dropped instead.
func (s *sched) requeue(t task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, _, ok := s.lookup(t)
	if !ok {
		return
	}
	j.inflight--
	s.requeueLocked(j, t, t.articleErrs)
	s.broadcast()
}

// retry records that server answered with an article error for the segment
// (a reply for this one article that is neither 430-like nor a connection
// failure, for example 503). The count is kept per segment and server and
// is not reset by other servers' attempts, so servers of one tier that
// take the segment in turn cannot keep it there. Below maxArticleRetries
// for that server it is a requeue that remembers the count; the attempt
// that reaches it is a miss on that server. It returns what the miss
// finished, or a zero result.
func (s *sched) retry(t task, server string) result {
	n := t.retriesBy(server) + 1
	if n >= maxArticleRetries {
		return s.miss(t, server)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	j, _, ok := s.lookup(t)
	if !ok {
		return result{}
	}
	j.inflight--
	s.requeueLocked(j, t, withRetry(t.articleErrs, server, n))
	s.broadcast()
	return result{}
}

// requeueLocked puts a returned segment back, as requeue describes, with
// the given article-error counts. The caller holds s.mu and has already
// counted the segment out of j.inflight.
func (s *sched) requeueLocked(j *queuedJob, t task, articleErrs []articleErr) {
	p := &pending{job: j, file: t.File, seg: t.Seg, tried: t.tried, articleErrs: articleErrs}
	switch {
	case j.paused:
		s.drop(p)
	case s.usableIn(t.tier, p.tried):
		s.queue(t.tier).pushFront(p)
	default:
		if tier, ok := s.firstUsableTier(p.tried); ok {
			s.queue(tier).pushBack(p)
		} else {
			s.parked = append(s.parked, p)
		}
	}
}

// snapshot returns copies of the bitmaps of every file that changed since
// the last snapshot and clears the dirty marks. The caller fsyncs those
// files and saves the snapshot; if saving fails it calls markDirty with
// the same snapshot so the next checkpoint retries it.
func (s *sched) snapshot() []fileProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []fileProgress
	for _, j := range s.jobs {
		for i, f := range j.files {
			if !f.dirty {
				continue
			}
			f.dirty = false
			out = append(out, fileProgress{Job: j.id, File: i, Done: f.done.Clone(), Missing: f.missing.Clone()})
		}
	}
	return out
}

// markDirty marks the files of a failed snapshot dirty again.
func (s *sched) markDirty(p []fileProgress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, fp := range p {
		if j, ok := s.byID[fp.Job]; ok && fp.File >= 0 && fp.File < len(j.files) {
			j.files[fp.File].dirty = true
		}
	}
}

// close wakes every waiting worker; next returns errSchedClosed from then
// on.
func (s *sched) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.broadcast()
}

// broadcast wakes every waiting worker. The caller holds s.mu.
func (s *sched) broadcast() {
	close(s.wake)
	s.wake = make(chan struct{})
}

// lookup returns the job and file of a task, or false when the job was
// removed. The caller holds s.mu.
func (s *sched) lookup(t task) (*queuedJob, *queuedFile, bool) {
	j, ok := s.byID[t.Job]
	if !ok || t.File < 0 || t.File >= len(j.files) {
		return nil, nil, false
	}
	f := j.files[t.File]
	if t.Seg < 0 || t.Seg >= f.segments {
		return nil, nil, false
	}
	return j, f, true
}

// resultOf reports what the last change to file f of job j finished. The
// caller holds s.mu.
func (s *sched) resultOf(j *queuedJob, f *queuedFile, missing bool) result {
	r := result{Missing: missing, FileDone: f.left == 0}
	if !r.FileDone || j.inflight > 0 {
		return r
	}
	for _, other := range j.files {
		if !other.heldBack && other.left > 0 {
			return r
		}
	}
	r.JobDone = true
	return r
}

// place puts a segment that is not in flight where it belongs: the
// failover queue of the first tier with a usable candidate, the parked
// list when its remaining candidates are all unreachable (or no server is
// usable or unreachable at all), or missing when no candidate is left. It
// reports whether the segment was marked missing. The caller holds s.mu.
func (s *sched) place(p *pending) (result, bool) {
	if !s.hasCandidate(p.tried) && s.anyAlive() {
		return s.markMissing(p), true
	}
	if p.job.paused {
		s.drop(p)
		return result{}, false
	}
	if tier, ok := s.firstUsableTier(p.tried); ok {
		s.queue(tier).pushBack(p)
	} else {
		s.parked = append(s.parked, p)
	}
	return result{}, false
}

// replan re-checks every pending segment after a server change: queued
// segments whose tier still has a usable candidate stay in place; all
// others, parked ones included, are placed again. It returns the segments
// that were marked missing and wakes the workers. The caller holds s.mu.
func (s *sched) replan() []missed {
	defer s.broadcast()
	old := s.queues
	s.queues = map[int]*failoverQueue{}
	var moved []*pending
	for _, tier := range slices.Sorted(maps.Keys(old)) {
		for _, p := range old[tier].all() {
			if s.usableIn(tier, p.tried) {
				s.queue(tier).pushBack(p)
			} else {
				moved = append(moved, p)
			}
		}
	}
	moved = append(moved, s.parked...)
	s.parked = nil

	var out []missed
	for _, p := range moved {
		if r, isMissing := s.place(p); isMissing {
			t := task{Job: p.job.id, File: p.file, Seg: p.seg, tried: p.tried, articleErrs: p.articleErrs}
			out = append(out, missed{Task: t, Result: r})
		}
	}
	return out
}

// markMissing sets the missing bit of a pending segment. The caller holds
// s.mu.
func (s *sched) markMissing(p *pending) result {
	f := p.job.files[p.file]
	f.busy.Clear(p.seg)
	if !f.done.Has(p.seg) && !f.missing.Has(p.seg) {
		f.left--
	}
	f.missing.Set(p.seg)
	f.dirty = true
	return s.resultOf(p.job, f, true)
}

// drop makes a pending or returned segment fresh again, so it is handed
// out from the bitmaps later. The caller holds s.mu.
func (s *sched) drop(p *pending) {
	f := p.job.files[p.file]
	f.busy.Clear(p.seg)
	f.cursor = min(f.cursor, p.seg)
	p.job.fileCursor = min(p.job.fileCursor, p.file)
}

// dropPending drops every pending segment of job j. The caller holds s.mu.
func (s *sched) dropPending(j *queuedJob) {
	ofJob := func(p *pending) bool { return p.job == j }
	for _, q := range s.queues {
		for _, p := range q.remove(ofJob) {
			s.drop(p)
		}
	}
	s.parked = slices.DeleteFunc(s.parked, func(p *pending) bool {
		if ofJob(p) {
			s.drop(p)
			return true
		}
		return false
	})
}

// queue returns the failover queue of a tier, creating it. The caller
// holds s.mu.
func (s *sched) queue(tier int) *failoverQueue {
	q, ok := s.queues[tier]
	if !ok {
		q = newFailoverQueue()
		s.queues[tier] = q
	}
	return q
}

// usableIn reports whether tier has a usable server that has not tried
// the segment. The caller holds s.mu.
func (s *sched) usableIn(tier int, tried []string) bool {
	for id, sv := range s.servers {
		if sv.priority == tier && sv.state == serverUsable && !slices.Contains(tried, id) {
			return true
		}
	}
	return false
}

// firstUsableTier returns the best tier with a usable server that has not
// tried the segment. With tried nil it is the tier that gets fresh
// segments. The caller holds s.mu.
func (s *sched) firstUsableTier(tried []string) (int, bool) {
	for _, tier := range s.tiers {
		if s.usableIn(tier, tried) {
			return tier, true
		}
	}
	return 0, false
}

// hasCandidate reports whether a server that is not failed has not tried
// the segment. The caller holds s.mu.
func (s *sched) hasCandidate(tried []string) bool {
	for id, sv := range s.servers {
		if sv.state != serverFailed && !slices.Contains(tried, id) {
			return true
		}
	}
	return false
}

// anyAlive reports whether any server is usable or unreachable. The
// caller holds s.mu.
func (s *sched) anyAlive() bool {
	for _, sv := range s.servers {
		if sv.state != serverFailed {
			return true
		}
	}
	return false
}
