# Roadmap

What is planned next for Downstream. Finished milestones (M0 to M12, D1, D2), with their decisions and "Done when" criteria, are in [docs/roadmap-history.md](docs/roadmap-history.md); code comments that cite "ROADMAP M<N>" point there. User-facing changes per release are in [CHANGELOG.md](CHANGELOG.md).

**Status:** release 0.0.4 is the latest. Downstream downloads NZBs from prioritised news servers with failover to backup and block accounts (with a quota per server), repairs with par2, unpacks rar and 7z, searches all Newznab indexers at once with its own query language, offers a SABnzbd-compatible API for Sonarr and Radarr, and ships as a container image for amd64 and arm64.

**Next:** M13 Statistics (below). After that, new work is taken from "Later". A new milestone gets its own section here with its tasks and "Done when", is built on `feat/m<N>-<slug>`, and moves to `docs/roadmap-history.md` once it is merged.

Open **(verify)** items in `docs/specs/` must be checked during the milestone that uses them.

---

## M13 Statistics (`feat/m13-statistics`)
A Statistics section under Settings shows what the instance has done: bytes over time, per server, per indexer, per category, success rate and post-processing. Statistics are durable: deleting history entries, servers or indexers does not shrink them; only "Reset statistics" clears them. Charts are hand-built SVG components (no new npm dependency).

Decisions:
- `job_stats` holds one row per finished job, without a foreign key, written in the same transaction as the history row; migration 0006 backfills it from `history`, `jobs` and `job_stages`.
- `jobs.indexer` records the indexer a search grab came from.
- `server_usage` loses its `ON DELETE CASCADE`, keeps a `server_name` snapshot and gains `missing` (articles the server did not have).
- `indexer_usage` counts searches, errors, latency and grabs per indexer name and day.
- `GET /api/stats?range=&bucket=` and `DELETE /api/stats`; the page refetches on `history.added`, no new SSE event and no polling.

Tasks:
- [x] T1 Contracts: migration 0006 with backfill, store and API stubs, DTOs, `docs/api.md` "Statistics", web types and `ApiClient` method, DESIGN.md chart tokens
- [x] T2 Store and API: `job_stats` written on every finish path, `Stats` aggregation (totals, series by day/week/month stacked by server, breakdowns by category/indexer/outcome, server and indexer tables, post-processing), `ResetStats`, handlers
- [x] T3 Engine and search: per-server missing articles booked through `SaveProgress`; indexer searches, errors, latency and grabs recorded; `jobs.indexer` set on grab
- [x] T4 Web: Settings → Statistics with range picker, KPI row, stacked bar chart, breakdown bars, server and indexer tables, post-processing block, reset with confirm, empty state; mock data and an empty scenario

Done when:
- [ ] Totals and charts survive deleting history entries and deleting a server; "Reset statistics" clears them (store tests)
- [ ] Migration 0006 backfills `job_stats` from an existing database (migration test)
- [ ] A segment missing on the primary and found on the backup counts one `missing` for the primary (engine test with `nntptest`)
- [ ] Indexer searches, errors and grabs are counted (search test with `httptest`)
- [ ] The Statistics page works against the mock (populated and empty) and against a real daemon, checked in the browser
- [ ] `make test` and `make lint` pass; `go list -deps ./cmd/downstream` has no cgo
- [ ] `code-reviewer` verdict is "ready to merge"

---

## Later (not scheduled)
Known non-blockers from the reviews, grouped by area. The milestone in brackets says where each one was found.

### Engine and post-processing
- Block accounts: a server with stored `quota-used-up` whose runner still runs gets `markOK` from ReloadServers; if the block runs out at that moment the stored status can stay `ok` until the next restart (M12 re-review)
- Block accounts: removing a block keeps the stored `quota_used_bytes`, so an API client that later sends only `quotaBytes` gets the old used amount back (M12 re-review)
- Post-processing: split-zip `.zNN` parts belong to no archive set, so they probably stay in the job folder after the zip is unpacked (M11 re-review)
- NNTP pool: while other connections are open, a 481/482 lowers the limit, so a password revoked mid-run never fails the pool and a refused login repeats on each probe (at most every 30 s); after N refused probes with no successful login, fail the pool (M11 review)
- NZB: the subject counter is stripped only with spaces around it (`yEnc(1/52)` is not) and only once (M11 nntp session)
- Specs: `docs/specs/nntp.md` "Real-world quirks" should mention refused logins over the connection limit; `docs/specs/nzb.md` the counter stripping and the accepted charsets (M11 nntp session)
- Engine tests: `sched_perf_test` now times `take` instead of `next`, so the scaling guard no longer covers `next`'s wait loop (M11 review)
- Job names: the character filter exists twice (`internal/api/nzb.go` `nzbName` and `internal/engine/jobs.go` `displayName`); let the API strip only path and extension and leave filtering to the engine. `engine.AddRequest.Name` is set only by tests (M3 re-review)
- Engine: the `RetryJob` race fix (history entry read under `e.mu`) has no deterministic test (M3 re-review)
- Engine: after a restart, a recovery volume finished before the restart also counts as owned by post-processing, so an external deletion of it goes unnoticed (M3 final review fixes)
- Detect a same-size file replaced while the daemon was stopped (startup checks only the size; M3 engine rework)
- Engine (M5 T3): `RetryStages` does not check that post-processing is wired in; jobs that `failUnloadable` fails again publish `history.added` without `Damaged`; the engine-pause tests rely on a slow fake server catching the download in flight (5/5 and 3/3 green, watch for flakes)
- Damaged flag (M5 review fixes and re-review): a job that ends through `failJob` loses finished bits that were not saved yet, so the saved damaged count can be ahead of the saved bitmap (no effect, the download retry is refused anyway); on the `failJob` path a periodic checkpoint that took its snapshot before a late damaged delivery can save its older count after `FinishJobWithDamage` (`failJob` does not take `ckMu`), so a download retry that cannot help may be offered in that narrow window; damaged counts of untrusted files are saved while their done bits are not (matters only for counting on a later repair retry); no store unit test of its own for `FinishJobWithDamage`; `engine/doc.go` still names `store.FinishJob`; the damaged-flag tests rely on in-order pipelined answers (stable 15/15, timing-dependent by design)
- Paths (M5 T2, final review): moving `incomplete` leaves the files of failed history jobs in the old folder (a retry downloads again or fails, `deleteFiles` misses them); a job already in post-processing still ends in the old `completed` folder; `freeSpace` runs under `e.mu` and `report()` can show the old folder's free space for about a second; `within` does not resolve symlinks; nested-folder errors always name `completed`; the watch folder is not checked against incomplete and completed; the queue check cleans the old path but the `moved` check does not; `MkdirAll` runs under `cmdMu` without `ctx`; without post-processing a completed job's output stays under `<incomplete>/<dir>`, so delete-with-files always keeps it
- Status: the ETA counts the bytes of paused jobs (M5 final review)
- Post-processing: a retried extract starts at `extracting` without par2, so damaged copies a repair left behind are moved as content (M3, documented in `docs/postproc.md`)
- Post-processing: a nested archive, or one renamed by par2, whose path contains `*` or `?` fails the job in `extracting`; rename the set before extracting or use 7z `-spd` (M3 final review)
- Post-processing: a crash between `claimDest`'s `Mkdir` and `SetOutputPath` leaves an empty `<name>` folder in the category folder; the resume claims `<name>.2` (no data lost; M3 final review)
- Post-processing: a crash while deleting the source of a cross-filesystem folder move leaves a leftover that resume copies again as `<name>.2` (M3 T3, accepted)
- par2 (2026-11-29 review, medium priority, moved out of M11 by the owner): smart par2 picks recovery volumes without regard to their set, so a job with one par2 set per episode downloads volumes of the wrong set and runs extra verify rounds; carry the need per set in `Outcome` (`internal/engine/commands.go` `releaseRecoveryLocked`, `internal/postproc/process.go`). Every incomplete par2 set gets all other files of the job as extra files, for verify and again for repair, so a 50 GB job with many sets reads hundreds of GB; pass only files that no other set explains (`internal/postproc/process.go`). par2 files without a `.par2` extension (fully obfuscated posts) are never used; recognise them by their magic `PAR2\0PKT` (`internal/postproc/process.go`, `internal/nzb/classify.go`). The last one overlaps "Renaming obfuscated files using par2 hashes" under Features
- Engine (2026-11-29 review): if saving `downloading` fails once, the job shows as `queued` for its whole download, with no speed and no progress events (`jobs.go` `startDownloading`); a missing watch folder logs a WARN every 5 s without backoff (`watch.go`); the first part delivered fixes the file size and no part is checked against its segment number (`assembly.go`); delete-with-files runs `RemoveAll` under `cmdMu` and blocks every command, and a crash before the removal leaves a folder nothing remembers (`commands.go`); NZB warnings are counted but never logged or shown (`commands.go`); `store.DeleteJob` wraps a failed DELETE as "read position" (`store/jobs.go`)
- Engine memory (2026-11-29 review, not measured): each worker keeps its largest body and decode buffer, about 300 MB at 200 workers and several GB with articles near the 32 MiB `MaxBodySize` (`worker.go`, `nntp/config.go`); startup parses every queued NZB under `cmdMu` and every queued job keeps its full segment list in memory (`resume.go`, `jobs.go`)
- yEnc and NZB (2026-11-29 review): a malformed `=yend` throws away a fully decoded body instead of keeping it as damaged (`yenc/decode.go`, suspected); the same message-id under two segment numbers is not detected, so one range stays zero while its bit says done (`nzb/parse.go`)
- Post-processing (2026-11-29 review): `checkTree` walks all of `_unpack` after every single extract (`process.go`); the tool output of a failed listing is thrown away, so the failure has no detail (`archive.go` `listArchive`); a short job password is masked in every log line and reason, which garbles the text and reveals the password (`process.go` `mask`); unrar reads `~/.rarrc`, add `-cfg-` (`archive.go`); a top-level archive whose name starts with `@` fails the job (`tools.go`); a chmod failure in `checkTree` is fatal, which may fail every archive job on vfat or exFAT (suspected); the whole file list goes on par2's command line and may exceed `ARG_MAX` at about 30,000 files (suspected); `process.go` has 1,640 lines and four concerns, split it into protect, extract and clean

### SABnzbd API (M7)
- After a `del_files=1` history delete removed a failed job's folder, Downstream's history still offers "Retry repair"/"Retry extract", which then fail at once; offer only "download" once `ForgetDownload` ran (needs a stored flag) (M7 review)
- `history.archived_at IS NULL` has no index, and archived rows are never removed, so each SABnzbd history poll scans more rows over time; add a partial index (M7 review)
- Queue delete with `del_files=1` treats any `Engine.DeleteJob` error after the job left the store as "removed, files kept"; a sentinel error from the engine for a failed file removal would make that exact (M7 review fixes)
- Two categories that differ only in non-ASCII case ("Ärzte" and "ärzte") can both exist, because SQLite NOCASE folds ASCII only; the SABnzbd API then shows two equal labels, add picks the first and the history filter the last. Refuse such names on create, or collect every stored name per label. A user category named `*` cannot be reached through this API (M7 re-review)
- Queue delete with `del_files=1` while the engine is not running lists an unknown id as removed (`status: true`; nothing existed) (M7 re-review)
- No regression tests for the SABnzbd key read without a write, for `ForgetDownload` running before the file removal (and keeping the files when it fails), or for a queue delete whose file removal fails (M7 re-review)
- Container check: a job added by Prowlarr through `addurl` from an indexer without `Content-Disposition` and without `<meta name>` is named after the URL's last path segment (`api`), as SABnzbd does; real indexers send the file name (M7 container check)
- `cat=default` and `cat=none` always mean Default, as in SABnzbd, so a user category named "None" cannot be picked through this API; the queue filter does not accept `default` while the history filter does (M7 review)

### Search and indexers
- Search: the run cache does not notice a newly enabled indexer until the run expires (M4 Phase A review)
- Search: job names are cut to 255 bytes but result titles to 512; the facet "1 to 5 GB" writes an inclusive range while the bucket is half-open; whether `imdb:… s02` without words counts as "no words" and whether history stores the trimmed query are open; `ep:0` with a season gives `S02E00` (M4 Phase A review)
- Search: `facets.go` has its own `facetOpnorm` beside the query parser's normalization, and `facetAdd` is an awkward generic helper; merge and simplify (M4 T6)
- Release names: a bare `X-Men` gives group `Men`, `Blade.Runner.2049.1080p` gives year 2049, `S01E02-E03` at the end gives group `E03` (M4 T4, documented in `docs/search.md`)
- Search service: keeping an unchanged indexer status reads then writes it (small race); add a store method that sets only `last_search_at`. Disabled indexers can still be retried inside a live run (M4 T7 review)
- Search service: a result can pick up older `ReleaseNames` than a concurrent GET, so `inQueue` flickers until the next GET; `Snapshot(id)` builds the snapshot twice when the flags changed; the response cache has no size bound (only TTL and 50 runs) (M4 T7 review)
- Search service: `Grab` and `RefreshCaps` are outside `Run`'s WaitGroup, so in a short window during shutdown they return `context.Canceled` instead of `ErrNotRunning`; a dial timeout just before our deadline shows as "Could not reach" instead of a timeout; the review fixes in `ec32b74` have no regression tests of their own (M4 T7 review)
- Grab: the suggested category is checked only after the NZB is downloaded (`internal/api/search.go`); a renamed category costs one indexer download before the 400 (M4 final review)
- Indexer client: the API key is matched only literally and case-sensitively when cleaning `DetailsURL`/GUID; also match its percent-encoded and upper-cased forms. `Item.GUID` is neither sanitized nor capped (M4 T2 review)
- Indexer client: `us-ascii`/`utf8` charset labels and a Content-Type charset without an XML declaration are rejected; RFC 822 zone names other than GMT/UTC (EST, PST, …) parse as offset 0; a raw `.nzb.gz` without `Content-Encoding` is `ErrNotNZB` (M4 T2 review)
- Indexers: `SetIndexerStatus` and `SetIndexerCaps` (`internal/store/indexers.go`) match only the id, so a search or test that started before the user changed the URL or key can save a stale status, or caps of the old URL that are then used for 24 h; match the stored URL/key too (M4 final review)
- Indexers: HTTP errors such as 404 or 500 read "Could not reach X." (M5 T11)
- Indexer test (M10 live check): a test still running at shutdown ends as 503 "Downstream is starting or stopping" and is logged at ERROR level
- M4 final review nits: the grab rate-limit message promises a retry time although grabs set no backoff (`service_grab.go`); a cancelled client request on an indexer test ends as 500 with an ERROR log (`isIndexerOutcome`); `indexer.Caps.Supports`/`HasCategory` are used only by tests and duplicated in `plan.go`; a stored indexer API key cannot be cleared (empty means keep); `docs/api.md` does not mention the 400 for `;` in an indexer URL
- Search (2026-11-29 review): local-only filters run over one page of the 100 newest items and nothing says so, so `age:>30d` finds almost nothing; read `newznab:response total` and show that more exist (`plan.go`, `indexer/client.go`). The season and episode filter drops tvsearch hits the indexer already matched: multi-episode names, season packs, absolute numbering (`filter.go`, `release.go`). The query length has no cap, list operators are quadratic and the cost lands under the service mutex (`query.go`); each snapshot build parses and matches every result again under that mutex (`service_run.go`). A category named `2160` and two indexers whose names normalize to the same text give facets that do not select their own value (`facets.go`). `opnorm` and the title tokenizer exist four times each (`query.go`, `filter.go`, `release.go`, `facets.go`, `dedupe.go`); the apostrophe fix in M11 has to change all of them
- Indexer client (2026-11-29 review): NZB links and redirects from an indexer may point at loopback or LAN hosts, a blind SSRF limited to GETs without credentials (`client.go` `nzbURL`, `http.go`); a 403 with an HTML body (WAF, geo block) marks the key as rejected (`http.go`)

### API, auth and daemon
- SABnzbd: the 64 KiB cap before the key counts field values only, not names or part headers (Go's multipart reader caps headers separately) (M11 re-review)
- Sessions: the event-stream re-check uses an injected clock, the auth middleware `time.Now`; use one clock for both (M11 re-review)
- Login (M8 re-review): the mock does not trim the user name and misses C1 control characters; editing the Default category does not close the first-run setup (harmless)
- Auth (M5 final review): `requireAuth` reads only the first `downstream_session` cookie, so a stale one in front shows the login again; the 403 text is inline in `api.go`
- Server test (M5 T10): only the 400 greeting keeps a saved server's status; a provider that answers 502 at its connection limit still marks the server `unreachable`. The router's 405 is still a bare "method not allowed"
- Servers: two servers can share a priority (M5 T11)
- History: the `damaged_segments` `EXISTS` runs per history row (M5 final review)
- Shutdown (M10 re-review): after the shutdown timeout `srv.Close()` does not wait for cut handlers, so `run` can close the store while one still finishes (logs an error; such a handler has not written a job yet). `TestRunShutdownClosesStalledUpload` only proves the connection did not stay open 10 s, not that the server closed it (require EOF or reset)
- Startup log: `listening` reports `data_dir` as configured (`./data`), not the absolute path, so the log does not show where the data actually lives (fix/relative-data-dir review)
- API (2026-11-29 review): the daemon-wide login limiter also blocks a login with the API key, the documented way back in, so ten wrong tries a minute lock everyone out (`login.go`); SSE writes have no deadline, so a client that vanished holds its handler for about 15 minutes (`events.go`); every stream converts and marshals each search snapshot on its own (`events.go`); the add-by-URL and upload paths exist twice, in `nzb.go` and `sabnzbd.go`; `docs/api.md` says 100 MiB for a SABnzbd body, but a urlencoded form is capped at 1 MiB
- Reverse proxy (2026-11-29 review): a path prefix (`/downstream/`) is not supported, because assets, `/api` and the cookie path are absolute, and the README does not say so (`web/vite.config.ts`, `session.go`)

### Web UI
- Block accounts: the size field reads "1,000 GB" as 1 GB (`serverForm.ts` replaces `,` with `.`); the preview shows it, but the input is accepted (M12 re-review)
- Block accounts: no SSE event refreshes the servers query, so used amount and status in Settings lag until the next refetch (M12 re-review)
- Block accounts: a server with `quota-used-up` counts as tested in the editor and saves without a new test (M12 re-review)
- `Logo` takes a `className` though both callers pass `size-5 shrink-0` and DESIGN.md fixes 20 px; the size could move inside the component (logo)
- `Logo.tsx` has no comment pointing at the Frost Rule's brand exception, so its frost could be mistaken for a state colour (logo re-review)
- Job detail (D2 Phase A): a per-file segment strip as in the D2 prototype (cells coloured by the server that delivered them, missing and repairing segments); needs per-segment data in `JobDetail` and the delivering server per segment stored by the engine
- Status API (D2 T2): `Status.speedHistory` is no longer shown by the UI; drop it from the API and the daemon or use it again
- Status API (fix/runbar-floor): `Status.freeBytes` is no longer shown by the UI; drop it from the API and the daemon or use it again
- UI (fix/runbar-floor review): "1/3 active" may be read as "one third" by screen readers (give it sr-only text "1 of 3 jobs active"); an empty queue reads "0/0 active" (could say "Queue empty"); the full-width run bar floor clips a `Menu` opened near the window bottom
- UI (fix/connection-state review): below 1100 px the centred sections shift sideways when the connection state appears or goes; on first load both the top bar and the run bar say "Connecting"; the top bar's `role="status"` sits on a `display: contents` span, which older Safari and Chromium ignore (an `inline-flex` span is safer); going offline can be announced up to three times (top bar, offline banner, run bar)
- Docs (fix/runbar-floor re-review): `docs/api.md` marks `Status.freeBytes` as unused by the UI but not `speedHistory`
- Add NZB (D2 T2): a drop or pasted link while the Add NZB form is open resets the form instead of adding to it
- Search (D2 T3): facet values reorder by count as indexers answer; the Syntax button is hidden on the phone; with two `cat:` values only one radio shows ticked and the "All" count leaves out results without a category; a short last word like `a` offers a completion, so Tab completes instead of moving on; a value the query names is hidden when its whole facet group is empty; the mock combines repeated value operators (`res:1080p res:2160p`) with AND, `docs/search.md` says OR
- Queue (D2 T4): a slow delete can close a job opened meanwhile; "Back to queue" pushes a history entry; stage words spill at about 1100 to 1200 px; a finished job opened by URL shows download facts and no failure reason; a finishing job briefly says "has left the queue"; `placeInLine` duplicates `jobView`; duplicate file names give duplicate React keys; the detail tabs lack Home/End; Tab skips the windowed list once the focused row scrolled out; an engine-paused job shows its notice three times on wide screens; a shared `Tabs` component; file progress in `job.updated` or the detail would replace the refetch
- History (D2 T5): per-status and per-category counts and "N of M entries" need counts in `HistoryPage`; the prototype's second failure sentence has no API field; the queue and history each have a `StageRoute`, merge them; "Delete entry…" can be clicked while a retry runs; Esc does nothing in the panel for an entry the list has not loaded; while History is empty a deep link shows only the empty state; the "Filters" heading precedes the page `h1`; `splitReason` cuts at the first ": "; `useHistoryActions` takes a list but gets one entry; a populated history was not checked against a real daemon (T10)
- Settings (D2 T6): no mock scenario for missing tools; the indexer "Supports" and "N results" columns need caps and counts on `Indexer`; Log out drops unsaved changes without asking; j/k in the server list is not announced (no `aria-activedescendant`); the server list keys also act in dialogs inside it and after a click in the editor padding; the dirty flag sticks when the edited item is deleted elsewhere; delete `onSuccess` checks a stale open editor; focus falls to `body` after Discard; the test result live region contains the "Show categories" button; on the phone Servers keeps `aria-current` on `/settings`; `EditToggle.disabled` is unused and Add has no `aria-controls`; a port changed and set back still counts as unsaved; `OfflineNote` exists twice (Settings and onboarding); focus after the first new server can miss the Add button
- First run and login (D2 T7): a wrong key can be announced twice; the heading focus uses `document.querySelector('#main h1')` instead of a ref; on the phone the step text is 13.5 px instead of 15 and the side spacing 4 px instead of 16; "Back" to Welcome moves focus twice; a skipped indexer shows as done in the step list (as in the prototype)
- Mock (D2 T8): the run bar's queue summary does not change after a grab in the mock; with reduced motion, opening the sheet starts many 0.01 ms transitions on its children (harmless)
- UI (D2 T10a): a search row for a downloading job says "Queued" (the API only sends `inQueue`); a search that failed offline keeps its "Can't reach Downstream" notice after reconnecting; the phone run bar with a warning takes about 200 px; the queue summary is left-aligned; History filters show no counts; search with no indexer shows an empty filter column; the row selection outline may not show in older Safari; `HistoryDetail` picks the full-row path by its label text
- Devstack (D2 T10a): Ctrl+C does not cancel the setup calls; it uses about 1.5 GB of RAM and takes up to 25 s to stop; `make lint` does not vet the `devstack` tag
- UI (D2 review): History's `act` compares a stale `openId` after the await, so a finishing retry can close an entry opened meanwhile (`HistoryPage.tsx`); the Add NZB form loses picked files and the link when the sheet closes because the connection dropped (`SheetHost.tsx`); a drop while offline still shows "Drop to add to queue" and then does nothing
- UI (D2 T10b): `ui/Table.tsx` still says a selected row gets a leading bar; `ui/Dialog.tsx` and `DesignPage.tsx` switch at `sm:`/`md:` instead of 760 px; `shell/useFlight.ts` hard-codes 460 ms and its easing instead of reading `--motion-travel` and `--ease-out`
- Web unit tests: decide on a test runner (vitest would be a new dev dependency) and test the pure auth/SSE/cache helpers from M5 T4 (`afterProbe`, `isFinished`, `isUnauthorized`, `createAuthStore`)
- Web build: the JS chunk is 568 kB (173 kB gzip, M10), over Vite's 500 kB warning (M5 review fixes)
- Job detail (M5 T6): no `failedStage` in `JobDetail`, so "Failed while …" uses the last stage in `stages`
- Queue (M5 T5, T11): no select-all (hurts with 500 jobs); in the windowed list, content above the table that changes height shifts the rendered rows until the next scroll, measured row heights are not reset after a rotation or resize, rows outside the window are missing for Tab, Ctrl+F and screen readers (no `aria-rowcount`), a row scrolled out of view loses checkbox focus and its open menu, and a minor animation-frame cleanup
- Queue and drawer (M5 T11, T12): "N par2 volumes are held back" still shows on completed jobs; on phones the "held back" badge is hidden while the note above the table still mentions it; the status line keeps the last speed while offline; a 409 when a job moves from extracting to cleaning between click and PATCH says "The job is no longer in the queue."
- Search UI (M5 T7): the expiry banner's icon wraps on phone; "Results from the other 1 indexer" wording; the skeleton stays under the banner when a search without results expires
- Settings and onboarding (M5 T8, T11): editing a saved server or indexer and testing before saving needs the password/key again (test with `{id, input}`); daemon 400 texts show at the top of the form instead of at the field; the UI requires an API key for a new indexer, the daemon does not; no upper bound for the speed limit; the host check accepts `host:abc`; `['tools']` belongs in `queryKeys.ts`; a server created in onboarding after a passing test stays "Not tested"
- Mock (M5 T11, T12): never repeats stages and has no final stage entry; always reports paths as writable; a resume in the middle of a download overwrites the downloading stage's start time
- Search UI (2026-11-29 review): two posts of one indexer merged into one result give duplicate React keys in the sources list, and an unknown size shows as "0 B" (`ResultsTable.tsx`); every j/k press and every snapshot re-renders all result rows (`SearchPage.tsx`, suspected, not measured)
- Settings and login (2026-11-29 review): passwords and keys stay in TanStack mutation `variables` after the input is cleared, although the comments say they are gone (`PasswordForm.tsx`, `KeyForm.tsx`, `LoginStep.tsx`, `LoginSection.tsx`); the API key is sent untrimmed, so a pasted trailing space costs a failed login (`KeyForm.tsx`); re-enabling or renaming a server asks "Save without a working test?" (`ServerEditor.tsx`); the speed limit rejects a decimal comma that the search size filter accepts (`DownloadsSection.tsx`)
- Shell (2026-11-29 review): the History failure badge stores a count, so it stays hidden after failures were removed in another browser (`useNewFailures.ts`); the whole shell re-renders on every job update because `useLastSeen` reads `dataUpdatedAt`, and the closed queue sheet still builds its rows (`Shell.tsx`, `QueueSheet.tsx`); the `Started` step and the start-up checks in `AppShell` have no error branch and no timeout (`OnboardingPage.tsx`, `AppShell.tsx`)

### Packaging (M6)
- Container e2e: `freePort` can lose its port to another process before the container binds it; a `go test -timeout` panic skips the cleanup (containers carry the label `downstream-e2e`); the test runs as the host uid, which is 1000 here, so a uid without a passwd entry (HOME=/) is only covered by reasoning; it calls `docker` only (Podman through its docker shim); `VERSION=dev` or a tree that turns dirty between `make docker` and `make e2e` fails the version check without saying why; the pre-commit hook does not lint the `e2e` tag (`make lint` does)
- Image: `WORKDIR /data` reads a `config.yaml` there silently; an image built with a plain `docker build .` (no `VERSION` build arg) reports `downstream dev`
- Build: `web/package.json` has no `packageManager` field, so the pnpm version can drift from the Dockerfile's; `git describe` runs on every `make` call, and a tag with `/` gives an invalid image tag
- Compose: if `./data` or `./downloads` is missing at the first `compose up`, Docker creates it as root and the daemon cannot write; the README's `mkdir -p` covers it, a clearer startup error would help; rootless Docker and Podman are untested
- Image (2026-11-29 review): no `HEALTHCHECK` (the image has no curl, so it needs a `downstream healthcheck` subcommand); the base images are pinned by tag, not by digest

### Release (M9)
- Release workflow (M9 review): "Re-run failed jobs" checks out the tagged commit again, so only failures outside the repo are fixed by a re-run (say so in `docs/releasing.md`); the image has no `org.opencontainers.image.created`/`revision` labels; description, source and license are written both in the Dockerfile and in the workflow annotations; setup-buildx pulls an unpinned `buildkit` image
- CI (M10 review): a pull request from a branch of this repo runs CI twice (`push` and `pull_request`, separate concurrency groups); cosmetic
- Post-processing with 7-Zip older than 25 (Ubuntu 24.04 ships 23.01): a zip with symlinks fails the job in `extracting` (`7z` exits 2, "Sub items Errors") instead of being extracted with the links removed; `TestExtractThenCheckTree_MaliciousZip` and `TestProcess_LinksFromArchivesAreRemovedWithAWarning/zip_with_symlinks` fail there. The image ships 25.01, and since 2026-11-28 the release test job runs in Debian trixie with the image's tools. Matters for installs from source on older distributions (M9 first release run)
- Release binaries: `linux/amd64` and `linux/arm64` tarballs with `SHA256SUMS` on the GitHub release, for installs without Docker (without `par2`, `unrar`, `7z`)
- CI (2026-11-29 review): nothing runs `govulncheck`, and nothing updates Go modules, npm packages or the pinned action SHAs (Dependabot or Renovate); the release workflow publishes the image without running the container end-to-end test (`make e2e`) against it

### Features
- RSS watchlists that grab automatically
- Notifications (ntfy, Discord, email)
- Renaming obfuscated files using par2 hashes
- Unpacking while the download is still running
- Archive password lists
