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
// The engine mutex guards command ordering and store writes; the scheduler
// has its own mutex. The order is always engine → scheduler. Workers never
// take the engine mutex while they hold the scheduler's.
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
//   - failed: it rejected the login or refused service. It is no longer a
//     candidate until ReloadServers resets it. Disabled and removed servers
//     are not candidates either.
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
// Cancellation is told apart from server failure by ctx.Err() of the
// caller's context, never by the error chain: an nntp dial timeout matches
// context.DeadlineExceeded while the caller's context is still live.
//
// # End of a download
//
// A job's download is finished when every file that is not held back is
// complete (each segment done or missing) and nothing is in flight. Until
// M3 adds post-processing, the job then ends as "completed" when no
// segment is missing or the job has a par2 index file (par2 can repair),
// and as "failed" otherwise. Damaged segments count as done. The files
// stay in the job directory.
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
package engine
