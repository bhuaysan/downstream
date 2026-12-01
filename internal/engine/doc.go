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
//   - the watcher, which polls the watch folder when one is set;
//     SetPaths stops it and starts a new one when the folder changes,
//   - the post-processing goroutine when Deps.PostProc is set (see
//     "Post-processing").
//
// Commands (AddNZB, PauseJob, ...) run in the caller's goroutine. They save
// every state change to the store before they publish it.
//
// # Locks
//
// The engine has four mutexes, always taken in this order:
//
//   - the paths mutex serialises SetPaths. SetPaths stops an old watcher
//     only after it released the command mutex, because the watcher's
//     AddNZB takes it.
//   - the command mutex serialises the commands and Run's startup.
//     Commands that wait for goroutines hold it while they wait:
//     DeleteJob and ResumeJob for the leases of their job, ReloadServers
//     for the runners it stops. Workers never take it.
//   - the checkpoint mutex serialises checkpoints, from the snapshot to
//     the end of store.SaveProgress, so an older snapshot is never saved
//     over a newer one. A reset of a job's files holds it until the reset
//     is saved. ReloadServers takes it together with the engine mutex while
//     it adds the unsaved usage to the stored used amounts of the blocks,
//     so no checkpoint is between collecting the usage and saving it; it
//     lets go before it stops runners, whose workers take it.
//   - the engine mutex guards the in-memory queue, the counters and the
//     warnings. Events are published while it is held, so they come out
//     in the order of the changes, each one after it was saved. AddNZB
//     stores a new job before it takes the mutex: creating a job does not
//     hold up the workers. ReloadServers reads the stored servers while
//     it holds the mutex: a runner saves its failure before it marks
//     itself failed under the mutex, so a stale status is never compared
//     with a failed runner.
//
// The scheduler and the event broker have their own mutexes, taken after
// the engine mutex and never the other way round: workers never take the
// engine mutex while they hold the scheduler's. A file writer's locks are
// always the innermost.
//
// A worker holds a lease on its job from the hand-out until the result is
// booked (reported to the scheduler and counted). A hold (DeleteJob,
// ResumeJob) stops new leases, pauses the job in the scheduler (which drops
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
// one of three states (a fourth, a used-up block, is a variant of failed):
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
//     counts as a transient error and leads to unreachable. Six 502
//     replies in a row without a delivered segment in between, from
//     recovery probes or from BODY commands that made the server
//     unreachable, refuse the account for good (15 to 20 minutes with the
//     probe pauses): the server becomes failed ("refused the service"). So
//     an account that answers the probe's DATE but sends 502 on every BODY
//     does not cycle between unreachable and usable for ever.
//     ReloadServers resets a failed server only when its definition
//     changed or its stored status is "ok" (a passed connection test).
//
// A server with a block (Server.QuotaBytes > 0) has a used amount in
// memory under the engine mutex: the stored QuotaUsedBytes read by Run and
// ReloadServers plus the body bytes booked since, saved or not; the download
// path never reads the store for it. When a booking brings the used amount
// to the block size, the worker reports the server failed with
// errQuotaUsedUp: the runner stops its workers and serverDown saves status
// "quota-used-up" with the used-up warning. Fetches in flight are cancelled
// by that report and their segments requeued; only deliveries that
// completed concurrently with the limit booking are still booked and
// counted, so the used amount overshoots the block by at most what the
// connections had in flight. Less
// than 10 % left shows a low warning (at most one warning per server; a
// login or reachability warning is never replaced). A server whose used
// amount is at its block size is not started, at Run or in ReloadServers: it
// gets no runner and is left out of the scheduler's server list like a
// disabled one, but still counts as a configured server. It is back in use
// when ReloadServers finds something left (a larger block or a lower used
// amount, never a passed connection test alone); a changed block size of a
// running server that has room only updates its numbers and its warning.
// ReloadServers also restarts a runner whose in-memory block was used up
// before the reload and has room after it, even when the runner has not
// reported the limit yet (r.quotaUsedUp): the reload then wins the race
// without breaking the rule below. It saves status "ok" for every
// used-up server it starts again, after it stopped the old runner, so a
// late quota-used-up save cannot land after it. The first delivered
// segment of a runner started from status "quota-used-up" (Run) saves
// status "ok" too.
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
// 411, 423 and 451 count like 430: some servers send them for a BODY by
// message-id (nntp.ErrNoSuchArticle). Any other reply to one article that
// is not a connection-level error (503, say) is retried; each server gets
// at most maxArticleRetries such replies per segment, counted across other
// servers' attempts, and the last one counts as a miss on that server. These replies neither count toward maxTransient nor reset
// it, so a server that answers every BODY with 503 never becomes
// unreachable; the cap moves each segment on.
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
// complete (each segment done or missing) and nothing is in flight. With
// Deps.PostProc the job then goes to post-processing (below), which asks
// for exactly the recovery blocks par2 verify is missing. Without it (the
// M2 end, kept for tests): if a segment is missing or damaged and
// recovery volumes are still held back, all of them are released first
// and the job keeps downloading; the job then ends as "completed" when no
// segment is missing or the job has a par2 index file (par2 can repair),
// and as "failed" otherwise, with its files in the job directory. Damaged
// segments count as done. A whole-file crc32 that does not match (checked
// when the file completes) counts as damage too, so the job is not taken
// for clean when no single segment was reported damaged.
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
// queue into the history. ENOENT on create means the job directory or the
// file vanished: the segment is requeued and the job is distrusted
// (below). The same holds for the job directory itself: a name the file
// system refuses (same errors) fails its job with a reason that names the
// folder.
//
// Data of a running job can stop matching its done bits. The engine finds
// it in four places: a write that cannot open its file because the job
// directory vanished (ENOENT) or because a file with done segments is
// gone, has another size or is no longer the file this run closed (such a
// file is never created again under its old bits), a checkpoint that finds an open file
// removed or replaced on disk, a failed fsync or close, and the check
// before a job finishes, which closes its files and checks each one's
// size and, for a file this run wrote, its inode and modification time
// (a file resumed from an earlier run is checked by size only). Each of
// them distrusts the job: it is paused with a warning in its log (the
// rest of the queue goes on; a failed fsync or close also pauses the
// queue as a disk problem), it gets no new segments, it stays out of
// checkpoints, so no bit is saved for data that may not be on disk, and
// it does not finish. A writer whose fsync or close failed never reports
// success again: after a failed fsync the kernel may have dropped the
// pages, and a retry can succeed without them. ResumeJob then holds the
// job until no worker writes to it, closes its files, clears the done
// bits and the size of every file that is distrusted, gone, of the wrong
// size or replaced, and saves that before the job is queued again, so
// those files are downloaded again and a crash cannot bring the old bits
// back. A job whose download had finished and that resets nothing
// finishes. A graceful stop resets and saves the files of a distrusted
// job the same way; the job stays paused.
//
// The scheduler's JobDone is authoritative: when it arrives while another
// worker has not yet recorded its file as complete, the job is finished as
// soon as that happens. A FinishJob that fails is retried on the next
// flusher tick; such a job gets no more segments and cannot be paused,
// resumed or released, but stays in the scheduler until it finishes so its
// unsaved bits still reach the next checkpoint. Only its first failure is
// logged at error level. The check before finishing runs on every retry.
//
// # Hand-off to post-processing
//
// finishLocked is the one place where a job's download ends; it is
// reached from finishDownload, the flusher's FinishJob retry and failJob.
// When it runs for a job that is not failing, no worker writes to the
// job, every file that is not held back is complete, and verifyFiles has
// closed every file, so its data is fsynced, and found it intact on disk.
// Without Deps.PostProc, finishLocked then saves the job as completed or
// failed with store.FinishJob. With it, finishLocked hands the job off
// (handOff): it sets job.postStart and wakes the post-processing
// goroutine. The job comes back to finishLocked with its outcome, which
// FinishJob saves (a failed FinishJob is retried as above).
//
// # Post-processing
//
// Run owns one post-processing goroutine (postLoop). It runs
// Deps.PostProc.Process for the jobs with postStart set, in queue order,
// one at a time, skipping paused and held ones; the global pause does not
// stop it. Each call gets a context derived from Run's, cancelled by a
// pause (verifying to extracting), by DeleteJob's hold and by shutdown,
// so the running tool is killed. The job keeps its state until Process
// enters a stage through the engine's Reporter, which saves the state
// and the stage timing, then publishes job.updated; it refuses once the
// call was cancelled, so a pause or delete is never overwritten. Progress
// is kept in an atomic and published by the reporter goroutine. A job in
// post-processing has no bytes left, gets no segments and is left out of
// the checkpoints' on-disk rechecks: repair renames files. Its bits still
// reach a checkpoint, in case the one before the hand-off failed. A
// restart tells a queued or paused job that waits for post-processing by
// its last stage row: a pause or resume records none, RetryJob records
// the stage it starts at, and a request for more blocks records
// downloading.
//
// The Outcome decides what follows (postEnded): completed and failed
// finish the job; NeedBlocks releases the volumes pickRecovery chooses
// and sends the job back to downloading, after which the next finish
// hands it off again at verifying. The files that were complete then
// belong to post-processing (postOwned): repair may have rewritten or
// renamed them, so neither intact nor the on-disk check at startup
// looks at them; a download retry ends that (endFailedRun, postRanOn).
// No status (cancelled) leaves the
// state, and the job starts again at restartStage: verifying, or cleaning
// when cleaning was interrupted. A job that is cleaning cannot be paused.
// DeleteJob waits for Process to return before it deletes. At startup a
// job saved in a post-processing state, or paused after one, skips the
// on-disk check and waits for post-processing at its restart stage.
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
// The same SaveProgress call adds the delivered bytes to the server_usage
// rows (booked at the day of the checkpoint, Progress.At), together with
// the articles each server did not have (430 and the replies that count
// like it, one per such answer; settleMiss). A server that missed a
// segment is in its tried set and is not asked again, but a pause, hold
// or restart drops the tried sets: a server asked again then counts
// again. It also adds the delivered bytes to the used amount of each
// server with a block; a crash loses at most the last interval of it. A
// job that ends (finishDownload, or saveFailing for a failing job) saves
// a checkpoint first, so its job_stats row sums all of its usage. The
// unsaved usage of a job that leaves the queue without one (deleted, or
// a checkpoint that failed) moves to the engine's pending usage (unlink),
// which the next checkpoint saves; a failed checkpoint puts it back there
// (restoreUsage). The in-memory amount of a block can run ahead of the
// stored one by the articles in flight when a block is used up.
// One exception: a job that is held (DeleteJob, ResumeJob) when the engine
// stops is left out of the final checkpoint, so its bits since the last
// checkpoint (and its per-server usage) are not saved; the restart's
// on-disk check covers its files and those segments are fetched again.
// When maxCheckpointFailures checkpoints in a row fail to save (a full or
// read-only data folder, a broken database), the queue pauses with
// WarnDiskFull until the user resumes, instead of downloading data whose
// progress cannot be saved.
package engine
