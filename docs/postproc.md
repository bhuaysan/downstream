# Post-processing (M3)

How a downloaded job is verified, repaired, extracted, cleaned up and moved. The tool facts (flags, exit codes, output lines) are in [specs/external-tools.md](specs/external-tools.md); this note says what we do with them.

## Who owns what

- **The engine owns the job.** The job stays in the engine's queue until it is completed or failed. The engine saves every state change, publishes it on SSE, handles pause, delete and retry, and calls `store.FinishJob`. Post-processing never writes job state itself.
- **`internal/postproc` does the work.** `Processor.Process(ctx, Job, Reporter) Outcome` runs the stages for one job and returns what happened. It calls the tools, writes the job log and moves the files. It does not import `engine`.
- Dependencies: `engine → postproc → store`. postproc defines the small interfaces it needs (`Reporter`, `Store`, see `internal/postproc/doc.go`). The engine implements `Reporter`; `*store.Store` implements `Store`.
- The engine runs **one** post-processing goroutine, owned by `Run`. It takes jobs whose download is finished in queue order, one at a time. Verify, repair and extraction are disk-bound, so running two at once only makes both slower. Downloads of other jobs go on meanwhile.

## State machine

```
queued → downloading → verifying ─┬─────────────→ extracting → cleaning → completed
             ▲                    ├→ repairing ──┘
             │                    └→ (need N blocks) ── release volumes ──┐
             └────────────────────────────────────────────────────────────┘
any stage ─→ failed            verifying/repairing/extracting ⇄ paused
```

| Stage | What runs | Next |
|---|---|---|
| `verifying` | `par2 v -q <index> <other files>` | 0 → `extracting`; 1 → `repairing`; 2 → ask for N blocks (below); other → `failed` |
| `repairing` | `par2 r -q <index> <other files>` | 0 → `extracting`; 2 → ask for N blocks; other → `failed` |
| `extracting` | `unrar x` / `7z x` per archive set, then nested archives | `cleaning`, or `failed` |
| `cleaning` | delete par2/archives (if the setting is on), move to the category folder | `completed`, or `failed` |

- **Skips.** `verifying` and `extracting` are always entered, so the stage list stays the same for every job; `repairing` only when a repair runs. No par2 index in the job (par2 files are found by name on disk and by their NZB kind): no verify. Then missing articles fail the job in `verifying` with the M2 reason ("... there is no par2 file to repair them."), and damaged articles (`Job.DamagedArticles`, yEnc CRC mismatches) with "N articles arrived damaged, and there is no par2 file to repair them." No archives: `extracting` logs "Nothing to extract." and moves on.
- **Several par2 sets.** Each index is verified with all other top-level files as extra files. Indexes that exit 1 are repaired; the blocks of all indexes that exit 2 are added up (below).
- **Files no par2 set protects.** `File.BadArticles` counts the missing and damaged articles of each file. par2 `-q` prints one line per file of the set (`Target: "<name>" - found.`, `- damaged. ...`, `- missing.`) and one per extra file it found data of a target in (`File: "<name>" - is a match for "<target>".`, `File: "<name>" - found N of M data blocks from "<target>".`). A target without any block left on disk shows only as `File: "<name>" - no data found.` in the verify; the repair names it after "Verifying repaired files:". So: a data file (not a par2 file) with bad articles that is neither a target nor tied to one ("from several target files" and a match on a file that is itself a target do not count) fails the job with "<name> has missing or damaged articles, and no par2 file protects it." (or "<name> and N other files have ..."): in `verifying` when every set verified complete, else in `repairing` after the repair, from the verify and repair output together. Exception: par2 cannot tie a file to its target when no block of it is left (an obfuscated name whose articles were all missing). While there are no more such files than incomplete targets that no file accounts for, they are taken for renamed copies, kept (a wrong guess must not lose a file) and named in a warn line. The acceptance is recorded in `.ds-copies.json` in the job folder after each successful `par2 r` (so a pause during the repair of a later set keeps what an earlier one settled), together with the damaged copies par2 tied to a target that repair rebuilt (fsynced; never moved; no NZB name can start with a dot, and a par2 set with a target of that name is refused as unsafe). Each copy is recorded as absent or with its size and modification time. A re-verify after a pause, restart or retry no longer shows the missing target (it was rebuilt), so a recorded copy counts as protected while every target it was taken for is a complete target and the copy is unchanged (a retried download that fetched some of it voids the record for it). Without a record a complete target proves nothing: a repair that only renamed a file into place and was stopped looks the same. A crash between the repair and the record fails the job on the restart, never the other way round. A recorded damaged copy counts as protected while it is unchanged and its target is complete (par2 does not scan extra files of a complete set, so a re-verify no longer ties it), and it is junk in cleaning, also in a resumed cleaning or a retried extract, which run no par2. If par2 printed no per-file line at all (an unknown build), the check is skipped with a warn line. After a repair, damaged files (bad articles) par2 tied to a target are junk and not moved; an intact one is content. par2's output is read from the last 4 MiB the tool printed: a set so large that its output passes that loses its first per-file lines, and those files then count as unprotected (the job fails rather than passes).
- **Category `postProcess: false`**: verify and repair still run (a "completed" job must be intact), but extraction and the deletion of par2 files and archives are skipped. The files are moved as downloaded. (Open decision 4 in the M3 plan report.) A category that no longer exists counts as folder "" with post-processing on, with a warn line in the job log.
- **Missing tool.** No `par2`: verify is skipped with a warning when no article is missing; with missing or damaged articles (`MissingArticles`, `DamagedArticles`) the job fails in `verifying` with "par2 is needed to repair this download, but it is not installed." No `unrar` (or `7z`) while the job has a rar (or 7z/zip) set: the job fails in `extracting` with "This download has rar archives, but unrar is not installed. Install it, restart Downstream and retry the extract." Tools are looked up at startup only.
- **Pause.** The global queue pause stops downloads, not post-processing. Pausing a job in `verifying`, `repairing` or `extracting` cancels the running tool (context), deletes the partial `_unpack` folder and saves `paused`. Resume saves `queued`; the engine sees the download is finished and starts again at `verifying`. Every stage before `cleaning` is safe to restart. Pausing a job in `cleaning` returns `ErrInvalidState` (409): cleaning deletes par2 files, so it cannot restart at verify.
- **Delete** during post-processing cancels `Process`, waits for it to return, then deletes as in M2.
- **Restart after a crash or shutdown.** A job saved in `verifying`, `repairing` or `extracting` starts again at `verifying`. A job saved in `cleaning` resumes cleaning (`Job.Start` = `cleaning`, with the stored `OutputPath`). Jobs in a post-processing state skip the M2 on-disk check: par2 repair renames and rewrites files, so the NZB file list no longer matches the disk.
- **Retry** (`POST /api/history/{id}/retry`) puts a failed job back at the end of the queue under its own id:
  - `download`: state `queued`. The done bits were kept (see store changes), the missing bits are cleared, so only missing segments and files that are gone are fetched again. Then post-processing runs from `verifying`.
  - `repair`: state `verifying` (repair always starts with a verify).
  - `extract`: state `extracting`.
  - The stage must not be later than the stage the job failed in: `repair` needs `failedStage` ∈ {verifying, repairing, extracting, cleaning}, `extract` needs {extracting, cleaning}. Otherwise 409. Completed jobs cannot be retried (409). The UI maps `cleaning` and `verifying` to `download`, which is always allowed.

## Asking the engine for more recovery blocks

M2 holds back par2 recovery volumes and has `pickRecovery` plus `Engine.ReleaseRecovery(ctx, jobID, blocks)`. M3 reuses both and drops the M2 stop-gap that releases every volume when a segment is missing.

1. The download finishes with volumes still held back. The engine does **not** release them; it starts post-processing.
2. `par2 v` exits 2 and prints `You need N more recovery blocks to be able to repair.` N counts only blocks that are not on disk, so held-back volumes are exactly what is missing.
3. `Process` returns `Outcome{Status: downloading, NeedBlocks: N}` when `Job.HeldBackBlocks ≥ N`. Otherwise it fails the job (`ErrNotEnoughBlocks`): "Repair failed: needs N more recovery blocks, none left on any server." when nothing is held back, "... only H are left to download." when too little is. A `par2 r` that exits 2 is handled the same way.
4. The engine releases volumes for N blocks (same choice as `ReleaseRecovery`), logs "Fetching N more recovery blocks (k files)" and sets the job back to `downloading`. When the download is finished again, post-processing starts again at `verifying`.
5. This ends: each round releases at least one volume, and the set is finite. If the line is missing but the exit code is 2, ask for all held-back blocks (`NeedBlocks` 0); with nothing held back the job fails with "Repair failed: par2 needs more recovery blocks, and none are left on any server."

If the released volumes themselves have missing articles, the next verify asks again for what is still short, or the job fails when nothing is left.

## Extraction

**Finding archive sets.** After repair, par2 has renamed obfuscated files to their real names, so detection by name is enough:
- rar: `*.part01.rar` / `*.part1.rar` (first volume of the new style), or `*.rar` with `*.r00`, `*.r01`, … `*.r99`, then `*.s00` … `*.s99`, `*.t00`, … (old style, up to `z99`), or a single `*.rar`. A set lists its volumes first volume first, then by number (`.r99` before `.s00`, `part9` before `part10`).
- 7z: `*.7z`, `*.7z.001`. zip: `*.zip`, `*.zip.001` (7z handles zip).
- Only the first volume is passed. A set is "all files of the same base name". The file's first bytes must carry the format's magic (`Rar!\x1a\x07`, `7z\xbc\xaf\x27\x1c`, `PK\x03\x04`); a file with an archive name but no magic is logged and left alone. Volumes without a recognised first volume (`a.r00` without `a.rar`, `a.part2.rar` without `a.part1.rar`, `a.7z.002` without `a.7z.001`) are no set: each such group gets one warn line and is left as files.

**Running the tools.** `exec.CommandContext` with an argument list, working directory = job directory, stdin empty, `WaitDelay` set so a killed tool cannot hang `Wait`. Output goes to the job log (see below). Commands:
- `unrar x -o+ -y -p- <first volume> <dest>/`; with a job password `-p<password>` (one argument).
- `7z x -y -bd -p -o<dest> <first volume>`; with a password `-p<password>`. For 7z, `<dest>` is relative to the job directory (the tool runs there): 7-Zip replaces every `*` in its `-o` path with the archive name, so an absolute path through a folder with a `*` in its name would extract outside the job. A relative `<dest>` with a `*` is refused. unrar gets the absolute path.
- Archive names with `*` or `?` (wildcards to both tools) or a leading `@` (a list file) are refused before a tool runs; `[` and `]` are allowed (not special to either tool). `nzb.SanitizeFileName` already replaces `*` and `?` in names from the NZB with `_`, so only names from inside an archive (nested sets) can still carry them.
- `<dest>` is a fresh folder (`.nested-N`, created with `Mkdir`) inside `_unpack` for every set, outer and nested: `Extract` counts everything in its destination against the size limit, so a shared folder would count earlier sets twice. After the set is extracted and checked, its entries are moved up (into `_unpack` for an outer set, next to the archive for a nested one) with `os.Root.Rename`. Folders of the same name from several sets are merged; a file name clash gets a `.N` suffix before the extension.
- A file name that starts with `-` is passed as `./<name>` so the tool does not read it as an option.
- Log lines show the command exactly as it runs (`extractCommand` builds the arguments for both), with every `-p…` argument replaced by `-p***`.

**Results.** unrar 0 and 7z 0 are success. unrar 1 and 7z 1 are success with a warning line (unrar uses 1 for skipped unsafe links). A password failure (unrar 11 or 255, or an unrar output line that starts with "Wrong password"; for 7z, exit 2 with an `ERROR:` line that contains "Wrong password?", for example "ERROR: Data Error in encrypted file. Wrong password? : a.txt", or the line "Can not open encrypted archive. Wrong password?"; the text must start a line, so a file called "Wrong password.txt" does not count) fails with "The archive needs a password." Every other code fails with "Extracting <archive> failed: <the tool's last output line>", cleaned up. A failed `extracting` removes `_unpack`.

**Security.** The tools already strip `..` and leading `/`, and unrar skips unsafe links (local checks in the spec). 7z still creates symlinks. So after every extraction pass, postproc checks `_unpack` itself; the tools are not trusted:
- Walk `_unpack` with `os.Lstat` (never following links), through an `os.Root` opened on the job directory, so no later file operation can leave it.
- Remove every symlink, device, FIFO and socket, and every regular file with more than one hard link. Log each one as a warning ("Removed link ok/link-out from the archive."). Downloads never need them.
- **Size cap:** each `Extract` call gets the limit min(`maxUnpackRatio × job size` − the bytes already in `_unpack`, the free space on the disk). Before a set is extracted, the total unpacked size from the listing (`unrar lt`, `7z l -slt`) must fit the limit. While a tool runs, a watcher sums the set's folder every 2 s and cancels the tool when the limit is passed. `maxUnpackRatio` = 4 (video releases are stored, about 1×); 7z/zip sets of text compress more, but 4× still leaves room. Failure: "The archive unpacks to more than 4 × the download size or to more than 100000 files. It was not extracted.", or "The archive needs more space than is free on the disk. It was not extracted." when the free space was the smaller limit. If the free space cannot be read, only the ratio cap applies.
- **Passwords on the command line.** unrar and 7z only take a password as an argument (`-p<password>`), so a local user who can read `/proc/<pid>/cmdline` can see it while the tool runs. We mask it in every log line and error, but cannot hide it from the process list. A daemon host is expected to be a single-user machine or a container.
- **Entry cap:** at most 100 000 entries per job. `Extract` checks it per call; the `_unpack` check after every pass counts all sets and passes together.
- **Nesting:** after the outer sets, archive sets found in `_unpack` are extracted next to themselves (through their own fresh folder, see above) and the nested archive files are deleted after success. A nested set that fails (a broken archive, a password failure, a missing tool, beyond the ratio cap) is left as a file with a warn line, its partial output is removed and the stage goes on; it is not tried again on the next level. A full disk, a stop and errors of postproc's own file operations still end the stage; a failing outer set still fails the job. Depth limit 3 (the outer archive is 1). Deeper sets are left as files with a warning. The checks above run after every pass, so a nested pass never writes through a link from an earlier one.
- **Names from the archive** are kept as given (the tools already sanitized them). The final move checks each name with `filepath.IsLocal` again.

## Cleanup and move

`cleaning` runs in this order:

1. **Choose the destination.** `<completed path>/<category folder>/<job name>`. The category folder must pass `filepath.IsLocal` ("" = the completed path itself); the job name goes through `nzb.SanitizeFileName`. If the name is taken, add `.2`, `.3`, … (as `engine.withCounter` does for files), up to `.999`. The destination is claimed with `os.Mkdir`, so two jobs cannot take the same name. Save it with `store.SetOutputPath` **before** moving anything; a resumed cleaning reuses the stored path.
2. **Pick the content.** The contents of `_unpack` first, then every top-level job file that is not junk. Par2 backups (`<name>.1`, … created by repair; on a resumed cleaning, a `<name>.N` next to an NZB file `<name>` that is not itself in the NZB) are always junk. With post-processing on and `cleanupAfterSuccess` on, par2 files (by name or NZB kind) and the volumes of the extracted sets (the sets found at the top level while `_unpack` exists) are junk too. Otherwise they are content and moved into the destination.
3. **Move** each entry with `os.Rename`. On `EXDEV` (different file systems, common with Docker volumes), copy with `ctx` checks into a staging folder `.ds-partial-<destination name>` next to the destination (same file system, a name no content can take), fsync every file and folder, rename the copy into place, fsync the destination folder, then delete the source. So a crash never leaves a truncated entry under a real name. The staging folder is removed after every cleaning, also a failed or stopped one, and at the start of a resumed one. A name clash inside the destination gets the same `.N` suffix. A resumed cleaning removes a source file whose identical copy (same bytes) is already at the destination instead of copying it again.
4. **Delete the job directory** with what is left (par2 files, archives when cleanup is on, the empty `_unpack`): the first volumes of archive sets after the other files and `_unpack` last, so a cleaning resumed after a crash still recognizes the extracted sets.

A move that fails (disk full, permission) fails the job in `cleaning`. Entries already moved stay at the destination; the reason names the destination. Failed jobs are never moved: their files stay in the incomplete folder for retry.

## Job log and history

- Each stage starts with `Reporter.Stage`, which the engine saves (`SetJobState` + `StartStage`) and publishes. `StageProgress` (0–1) comes from `Reporter.Progress`: it advances per par2 index, per archive set and per moved entry. Tool percentages are not parsed (the output is read when the tool has finished).
- postproc writes `job_log` lines through `Store.AppendLog`, with the stage and a level:
  - info: a start and an end line per stage, the command of each tool call (passwords masked), the tail of each call's output (also for successful calls, so the log shows what par2, unrar and 7z did), "Moved to /downloads/complete/TV/Name".
  - warn: removed links, deeper nesting, nested sets left as files, volumes without their first volume, unrar/7z warning exits.
  - error: the failure reason.
- The tool output is kept in memory, capped to the last 64 KiB per call, made valid UTF-8 and stripped of control characters other than newlines and tabs. Its tail goes into the job log for every call; for a failed stage it also becomes `Outcome.FailureOutput`, saved in `jobs.failure_output` and shown collapsed in the UI. The job password is masked in all of it.
- The engine writes the history entry with `FinishJob`: `completed` with `OutputPath`, or `failed` with `FailedStage`, the plain `FailureReason` and `FailureOutput`.

## Tools: discovery, paths, status

- **Paths live in `config.yaml`**, section `tools` (`par2`, `unrar`, `sevenzip`), with `DOWNSTREAM_PAR2`, `DOWNSTREAM_UNRAR`, `DOWNSTREAM_7Z`. Empty means look up on `PATH` (`par2`; `unrar`; `7z`, then `7zz`). Why not SQLite: the "Where settings live" rule puts what the user edits in the UI (servers, indexers, categories, download folders) in SQLite and startup settings in `config.yaml`. A tool path belongs to the installation (Docker image or host packages), is read once at startup and changes only with a restart, like the listen address and the data dir. The UI only shows it.
- **Discovery** (`postproc.Discover`) runs once at startup: `exec.LookPath`, then the version command with a 5 s timeout (`par2 -V`, `unrar`, `7z`; all exit 0) and the first non-empty output line as version. A missing or broken tool is logged at warn and disables only its stage. `postproc.New` logs a warn line (`tool`, `version`, `minimum`) for unrar below 6.12 (CVE-2022-30333) and 7-Zip below 25.01 (CVE-2025-55188, every p7zip build), because link safety while the tool runs depends on its build; the tool is still used. A version line it cannot read gives no warning.
- **Status endpoint:** `GET /api/tools` → `ToolStatus[]` (`name`, `available`, `path`, `version`, `message`). Added to `docs/api.md`, `types.ts` and both clients in M3 planning.

## Changes outside postproc

**Engine** (after the recovery-path rework is merged):
- `Deps.PostProc` (an interface in `engine`: `Process(ctx, postproc.Job, postproc.Reporter) postproc.Outcome`). Nil keeps the M2 end of a job, so the M2 tests stay valid.
- `finishDownload`: start post-processing instead of `releaseAllRecovery` + `finishLocked`; close the job's files first and leave the job out of rechecks and checkpoints from then on.
- The post-processing goroutine, the `Reporter` implementation, the `Outcome` handling (finish, fail, release N blocks).
- Pause, resume, delete and startup for the post-processing states, as above. Post-processing jobs count as active with 0 bytes left.
- `RetryJob(ctx, id, stage)` and `CategoriesChanged(ctx)` (reloads the category names of queued jobs after a category rename or delete and publishes `job.updated` for changed jobs).

**Store** (signatures in `internal/store/postproc.go`): categories CRUD, `ListHistory`, `HistoryEntry`, `DeleteHistory`, `RequeueJob`, `SetOutputPath`; `FinishJob` keeps the NZB and the bitmaps of failed jobs and saves `HistoryEntry.FailureOutput`. No new migration is needed.

**Config:** the `tools` section above.

**API:** `GET /api/history`, `POST /api/history/{id}/retry`, `DELETE /api/history/{id}`, `/api/categories` CRUD, `GET /api/tools`.

## Test fixtures

- **par2:** created at test time with `par2 c` in `t.TempDir()`; the test skips when `par2` is missing.
- **7z/zip:** created at test time with `7z a` (skip without `7z`). Malicious zips (`../x`, absolute paths, symlinks) are built in Go with `archive/zip`.
- **rar:** we have no `rar`, and we download nothing. Tests build **RAR5 archives with the "store" method** in Go: a test helper writes the signature, main header, file headers (with CRC32, Unix mode, optional symlink redirection record) and the end header, as described in [specs/rar5.md](specs/rar5.md). Store-method RAR5 needs no compression code. A prototype of exactly this was accepted by `unrar` 7.23: single archives, a two-volume `.part1.rar`/`.part2.rar` set, a rar inside a rar, and archives with `../`, absolute and symlink entries. The `test-writer` writes the helper as `internal/postproc/rar5_test.go`; no binary fixture is committed. Encrypted rar cannot be built this way (it needs AES), so the rar password path is tested with a fake tool script, and against real unrar only by hand.
- **Fake tools** for exit-code and output handling: small shell scripts written to `t.TempDir()` that print a given output and exit with a given code. They are run directly (never through `sh -c` by our code; the script's own `#!/bin/sh` line is fine).
