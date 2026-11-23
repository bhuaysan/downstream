// Package engine downloads queued NZB jobs: it schedules segments over the
// configured news servers, decodes them, writes them at their offset into
// pre-allocated files, saves resume state, enforces the speed limit and
// holds back par2 recovery volumes until they are needed.
//
// # Ownership
//
// Engine.Run owns every goroutine of the engine and returns only after all
// of them have stopped and the final resume checkpoint is saved:
//
//   - one server runner per enabled server, which owns an nntp.Pool and
//     connections × nntp.DefaultPipelineDepth worker goroutines (Pool.Body
//     is synchronous, so the workers are what fills the pipeline),
//   - the flusher, which saves a resume checkpoint every FlushInterval,
//   - the reporter, which publishes status and job progress once a second,
//   - the watcher, which polls the watch folder when one is set.
//
// Commands (AddNZB, PauseJob, ...) run in the caller's goroutine. They save
// every state change to the store before they publish it.
//
// # Locks
//
// The engine has three mutexes, always taken in this order:
//
//   - the command mutex serialises the commands and Run's startup.
//     Commands that wait for goroutines hold it while they wait:
//     DeleteJob for the leases of its job, ReloadServers for the runners
//     it stops. Workers never take it.
//   - the checkpoint mutex serialises checkpoints, from the snapshot to
//     the end of store.SaveProgress, so an older snapshot is never saved
//     over a newer one. A recheck holds it while it resets a job's files.
//   - the engine mutex guards the in-memory queue, the counters and the
//     warnings. Events are published while it is held, so they come out
//     in the order of the changes, each one after it was saved. AddNZB
//     stores a new job before it takes the mutex: creating a job does not
//     hold up the workers.
//
// The scheduler and the event broker have their own mutexes, taken after
// the engine mutex and never the other way round: workers never take the
// engine mutex while they hold the scheduler's. A file writer's locks are
// always the innermost.
//
// A worker holds a lease on its job from the hand-out until the result is
// booked (reported to the scheduler and counted). A hold (DeleteJob, a
// recheck) stops new leases, pauses the job in the scheduler (which drops
// its pending failover segments with their tried sets) and cancels its
// fetches; waiting for the leases then quiesces the job: no write is
// running and no result is in flight or unbooked, so its files can be
// closed and its bits changed. A held job stays out of checkpoints. Holds
// nest; the last one restores the job's pause state and finishes it if
// JobDone or a failure came meanwhile.
//
// # Failover
//
// Servers are grouped into tiers by priority (lowest number first);
// servers with the same number share a tier and its load. A server is in
// one of three states:
//
//   - usable: it gets segments;
//   - unreachable: it failed transiently maxTransient times in a row and is
//     retried after a backoff. It gets no segments but is still a candidate
//     for every segment it has not tried, so segments wait for it;
//   - failed: it rejected the login (481/482, insecure auth, 480 after the
//     pool's re-login). It is no longer a candidate until ReloadServers
//     resets it (see below). Disabled and removed servers
//     are not candidates either. A 502 is not a failure at first:
//     providers send it when the account is at its connection limit, so it
//     counts as a transient error and leads to unreachable. When the
//     recovery probe of an unreachable server gets 502 six times in a row
//     (about 20 minutes), the account is refused for good and the server
//     becomes failed ("refused the service"). ReloadServers resets a failed
//     server only when its definition changed or its stored status is
//     "ok" (a passed connection test).
//
// A segment starts in the best tier that has a usable server. On 430 (or a
// body that is not usable yEnc) the server is added to the segment's tried
// set and the segment moves to another candidate of the same tier, then to
// the next tier with a candidate. A segment with no candidate left is
// missing, unless no server is usable or unreachable at all: then the
// engine waits with a warning instead of marking the queue missing. A
// server becoming failed, disabled or removed can leave waiting segments
// without a candidate; they become missing at that moment.
//
// A server's state changes only in its runner, after the runner stopped
// its workers, or in ReloadServers, after it stopped that runner. So the
// server of a worker that requeues a segment is always usable, and
// requeue never has to mark a segment missing.
//
// Cancellation is told apart from server failure by ctx.Err() of the
// caller's context, never by the error chain: an nntp dial timeout matches
// context.DeadlineExceeded while the caller's context is still live.
//
// # End of a download
//
// A job's download is finished when every file that is not held back is
// complete (each segment done or missing) and nothing is in flight. If a
// segment is missing or damaged and recovery volumes are still held back,
// all of them are released first and the job keeps downloading, so a
// later repair finds every block on disk (M3 replaces this with the exact
// block count from par2 verify). Until M3 adds post-processing, the job
// then ends as "completed" when no segment is missing or the job has a
// par2 index file (par2 can repair), and as "failed" otherwise. Damaged
// segments count as done. The files stay in the job directory.
//
// A job whose stored NZB is missing, empty or cannot be parsed, or whose
// stored files no longer match it, is saved as "failed" with the reason at
// startup; the others
// load normally. A store error while loading (busy, I/O) still fails the
// start, so a transient error never fails a healthy job. Done bits that
// the start clears for a file missing on disk are saved before any
// download begins.
//
// A file that cannot be created because of its name (ENAMETOOLONG,
// EINVAL, EILSEQ, EISDIR, ENOTDIR, EFBIG) fails only its job, with a
// reason that names the file. Every other create, open or write error
// (ENOSPC, EDQUOT, EROFS, EACCES, EIO, ESTALE, ...) is a disk problem: the
// queue pauses with WarnDiskFull, so a broken mount never drains the
// queue into the history. ENOENT on create means the job directory
// vanished: the directory is opened (and created) again and the segment
// is retried.
//
// Data can vanish while the job runs: ENOENT on create, a checkpoint that
// finds an open file no longer at its path, or a file with done segments
// that is gone or has the wrong size when the job is about to finish. Each
// of them flags and holds the job at once; the flusher then waits for its
// leases and, with the checkpoint mutex held, closes its files, clears the
// done bits and the size of every file with done segments that is gone,
// has the wrong size or was replaced, and saves that before it resumes
// the job, so those
// segments are downloaded again and a crash cannot bring the old bits
// back. If saving fails, the job stays held and the next flusher run tries
// again. A recheck that clears nothing for a job that was about to finish
// finishes it. A file that cannot be closed may not have its data on disk:
// the queue pauses, the file stays out of checkpoints, and a recheck
// clears its done bits like those of a lost file, so it is downloaded
// again. The same holds for a completed file whose close fails.
//
// The scheduler's JobDone is authoritative: when it arrives while another
// worker has not yet recorded its file as complete, the job is finished as
// soon as that happens. A FinishJob that fails is retried on the next
// flusher tick; such a job gets no more segments and cannot be paused,
// resumed or released, but stays in the scheduler until it finishes so its
// unsaved bits still reach the next checkpoint. Only its first failure is
// logged at error level. A completed file that was closed and later
// vanishes is found by the check before the job finishes.
//
// # Resume
//
// Finished and missing segments are tracked as one bitmap each per file
// (store.Bitmap, bit = segment index in nzb.File.Segments). A checkpoint
// first fsyncs every file with new bits, then saves the bitmaps with
// store.SaveProgress in one transaction, so a stored bit never points at
// data that is not on disk. Checkpoints run every FlushInterval, when a
// file completes, when a job is paused and on shutdown: a graceful stop
// downloads nothing twice; a hard crash repeats at most the last interval.
// One exception: a job that is held for a recheck when the engine stops is
// left out of the final checkpoint, so its bits since the last checkpoint
// (and its per-server usage) are not saved; the restart's on-disk check
// covers its files and those segments are fetched again.
package engine
