# Roadmap

Each milestone is built on its own branch, `feat/m<N>-<slug>`, and merged into `main` once every box under "Done when" is ticked. Tick tasks off (`[x]`) as you finish them, in the same commit as the work.

**Status:** M0, M1, D1, M2, M3, M4 and M5 are merged. The daemon starts and serves the UI; the protocol layer (`nzb`, `yenc`, `nntp`, `nntptest`), the download engine (`store`, `engine`, queue/server/status/SSE API) and post-processing (`postproc`: par2 verify/repair, unrar/7z extraction, cleanup and move; history, categories and tools API), and indexers and search (`indexer`, `search`; Newznab client, query and release-name parsers, fan-out, dedupe/ranking, indexer and search API) are on `main`; the D1 UI prototype runs on mock data (`VITE_API_MOCK=1`) with `DESIGN.md` and the final `docs/api.md`. The web UI runs against the real daemon (browser login with a session cookie, every screen on real data, the mock stays for UI work). Next: M6. D1 left a few deferred items, listed under D1.

Open **(verify)** items in `docs/specs/` must be checked during the milestone that uses them (M1: NZB link, resolved; M3: par2 exit codes, par2 output text, 7z password flag, resolved; M4: Newznab error codes and subcategories, resolved).

**Order:** M0 first. Then the backend milestones M1 → M4 run in sequence, and the design track **D1** runs in parallel to them in its own worktree (branch `feat/d1-ui-design`). M5 connects the D1 prototype to the real API and needs both D1 and M4. M6 comes last.

---

## M0: Scaffold (`feat/m0-scaffold`)
- [x] Directory layout as described in CLAUDE.md
- [x] `cmd/downstream/main.go`:
  - [x] Flags: `--config` and `--data-dir`
  - [x] slog setup
  - [x] Graceful shutdown on SIGINT/SIGTERM
- [x] `internal/config`: load `config.yaml`, apply defaults, environment overrides (`DOWNSTREAM_*`)
- [x] `config.example.yaml`
- [x] `internal/api`: chi router, `GET /api/health`, API-key middleware
- [x] `web/`:
  - [x] Vite + React + TS (strict), Tailwind, TanStack Query
  - [x] App shell with navigation: Queue, History, Search, Settings
- [x] `internal/webui`: `go:embed` of `web/dist`, with an SPA fallback to `index.html`
- [x] Makefile targets: `build`, `test`, `lint`, `dev`, `web`
- [x] `.gitignore`, `.editorconfig`, `.golangci.yml`, `README.md`

**Done when:** `make build` produces `bin/downstream`. Running it serves the UI shell, and `/api/health` returns 200. `make lint` passes.

---

## D1: UI/UX design (`feat/d1-ui-design`, parallel to M1–M4)
Goal: a complete, clickable UI prototype in `web/` that runs on mock data, plus the design system and the API contract the backend milestones implement. Mainly UI and UX work, done with the design skills (see `docs/claude-workflow.md`, "Design track").

Starts after M0 is merged. Runs in its own worktree. Touches only `web/`, `DESIGN.md`, `PRODUCT.md`, `docs/ux-flows.md`, `docs/api.md` and the design tool's `.impeccable/` folder.

**UX foundations**
- [x] User flows written down in `docs/ux-flows.md`:
  - [x] First run: add a server, test it, add an indexer, test it
  - [x] Search → filter with facets → grab → watch progress → find it in history
  - [x] Manual add: drop an NZB, paste a URL
  - [x] Something goes wrong: failed article, failed repair, indexer down, server rejects login, disk full
- [x] Screen inventory with every state per screen: empty, loading, partial (some indexers failed), error, offline daemon
- [x] Information architecture and navigation, keyboard shortcuts (for example `/` focuses search, `p` pauses all)

**Design direction and system**
- [x] Visual direction agreed with the user, using the `impeccable` skill
- [x] Design tokens as CSS variables / Tailwind theme: colors (light and dark), typography, spacing, radii, motion
- [x] Base components: buttons, inputs, select, toggle, table, badge, progress bar, toast, dialog, drawer, empty state, skeleton
- [x] UI copy (labels, tooltips, empty states, error messages) reviewed with the `plain-human-docs` skill

**Screens (on mock data)**
- [x] Mock API layer in `web/src/api/mock/` that implements the same client interface as the real one, switched on with `VITE_API_MOCK=1`. Fixtures are fake and realistic: long release names, 40+ jobs, failing indexers.
- [x] Queue: live progress and speed, ETA, reorder, pause/resume, NZB drop zone
- [x] Speed and throughput chart, built with the `dataviz` skill
- [x] Search: query bar with syntax highlighting and operator autocomplete, facet sidebar, dense results table, per-indexer error banner, grab with category picker
- [x] History: status, stage log drawer, retry
- [x] Settings: servers, indexers (with caps preview), categories, paths, speed limit
- [x] Global status bar and first-run onboarding

**Quality**
- [x] Responsive: desktop first, usable on tablet and phone (checked in the browser pane at all three widths)
- [x] Accessibility: full keyboard navigation, visible focus, WCAG AA contrast in both themes, `prefers-reduced-motion` respected
- [x] Finish review with the `impeccable-finish-reviewer` agent, findings fixed
- [x] `DESIGN.md` written from the finished build with the `impeccable-documenter` agent
- [ ] Tablet (`md`–`lg`): collapse the 196 px rail to icons with their keys, so Search keeps its Tags column (finish review, deferred)
- [ ] Deferred from the D1 code review, to build when the real API is connected (M5) or later:
  - [ ] Drag to reorder the queue and the server list on desktop (keyboard and menu reorder already work)
  - [ ] Change the category of several selected jobs at once
  - [ ] Virtualised queue list for 500+ jobs (see M5, large queues)
  - [ ] Screen readers: make the keyboard lists real grids (`role="grid"`, rows and cells) so the highlighted row is announced reliably; today they use `aria-activedescendant` on a group
  - [ ] Save a search from the UI (`POST`/`DELETE /api/search/saved` were removed from the contract until then)

**API contract**
- [x] First draft of `docs/api.md` right after the mock layer exists, merged to `main` early so M2 can build against it: endpoints, request/response DTOs, SSE event types.
- [x] Final `docs/api.md` matching everything the finished prototype uses. M2–M4 implement against it; changes on either side go through this file.

**Done when:** you have approved the direction and the prototype. Every screen and state in the inventory works on mock data. `pnpm -C web build`, type-check and lint pass. `DESIGN.md` and `docs/api.md` exist and match the prototype.

---

## M1: Protocol layer (`feat/m1-protocol`)
- [x] `nzb`:
  - [x] Parse files, segments (number, bytes, message-id), groups and meta (password, title)
  - [x] Classify files: par2 index, par2 volume, rar volume, other
- [x] `yenc`:
  - [x] Decode `=ybegin` / `=ypart` / `=yend`, with escaping and dot-stuffing
  - [x] Check CRC32 per part and for the whole file
  - [x] Return part begin/end offsets
- [x] `nntp` client:
  - [x] TLS and plain connections, `AUTHINFO USER/PASS`
  - [x] `BODY <id>`, `STAT`, `GROUP`, `DATE`
  - [x] Map response codes to errors: `ErrNoSuchArticle` (430), auth failure, too many connections
- [x] `nntp` pipelining: several `BODY` commands in flight per connection, with a configurable depth
- [x] `nntp` pool:
  - [x] One pool per server, connection limit, idle timeout, reconnect with backoff
  - [x] Test-connection helper for the UI
- [x] `nntptest`:
  - [x] In-process fake server with configurable articles, auth, 430s, delays and dropped connections
  - [x] Helper that turns a file into yEnc articles plus a matching NZB

**Done when:**
- The decoder tests pass against reference vectors, including CRC mismatches.
- The client works against `nntptest` with auth, pipelining, 430 handling and reconnects.
- `go test -race ./internal/...` is green.

---

## M2: Download engine (`feat/m2-engine`)
- [x] `store`: embedded migrations and the tables:
  - `servers`, `indexers`, `categories`, `settings`
  - `jobs`, `job_files`, `segments_done` (bitmap), `history`, `job_log`
- [x] Repositories with tests (use a temporary SQLite file)
- [x] Queue: add, remove, reorder (priority is the queue position, as in `docs/api.md`), and pause/resume per job and globally
- [x] Scheduler:
  - [x] Hand segments to per-server workers
  - [x] Try servers in priority order, falling through on 430
  - [x] Mark a segment failed only after every server misses
  - [x] Tell cancellation apart from server failure with `ctx.Err()`, not the error chain: a pool dial that hits its own `ReadTimeout` returns an error that matches `context.DeadlineExceeded` while the caller's context is still live. Either check `ctx.Err()` in the engine, or make `nntp.Pool` map its own dial timeout to a non-context error.
- [x] File assembly: pre-allocate, then `WriteAt` at the yEnc part offset, then fsync and close
  - [x] Damaged parts (`yenc.ErrSizeMismatch`, `ErrCRCMismatch`, `ErrTruncated`) can carry more `Data` than their range: clamp to `End-Begin` before writing at `Begin`, so a bad part never overwrites its neighbour
- [x] Resume: save the bitmap and skip finished segments after a restart. A checkpoint fsyncs the data before it saves the bits; a graceful stop re-downloads nothing, a hard crash at most the last checkpoint interval (2 s)
- [x] Speed limit (token bucket) that can be changed at runtime
- [x] Smart par2: hold back recovery volumes and release them on demand
- [x] API:
  - [x] `POST /api/nzb` (upload or URL)
  - [x] `GET/PATCH/DELETE /api/queue...`
  - [x] `/api/servers` CRUD plus `POST /api/servers/{id}/test`
    - [x] Give `nntp.TestConnection` a deadline (for example `ReadTimeout`): without one, a server that accepts and never greets hangs the request, because the dialer timeout only covers the TCP connect.
- [x] `nntp.Pool`: a dial that was already in flight when a 400 arrived and then succeeds counts as a successful probe, so a second "too many connections" warning can follow. Only clear the lowered-limit state for dials that started as probes.
- [x] `nzb.Parse`: summarise the remaining per-segment warnings (unsafe or duplicate message-ids, invalid or too-high numbers) per file and kind, like the `bytes` warning, or cap `len(Warnings)`, so a hostile NZB cannot produce millions of warning strings for the API and UI.
- [x] SSE `/api/events`: job progress, speed, state changes
- [x] Watch folder for `.nzb` files

**Done when:** (met: `TestE2EBasicDownload`, `TestE2EFailoverAcrossTiers`, `TestE2EResumeAfterGracefulStop` / `TestE2EResumeAfterHardCancel` / `TestE2EResumeAfterCrash`, `TestE2ESpeedLimit`) the end-to-end test downloads a file through `nntptest` and its SHA-256 matches the original. It must also pass these variants:
- Failover to a backup server
- Killing and restarting the engine part-way through
- The speed limit being respected, within a tolerance

---

## M3: Post-processing (`feat/m3-postproc`)
- [x] Tool discovery: `par2`, `unrar`, `7z`, with configurable paths and a status endpoint
- [x] Verify with `par2 v`. Run `par2 r` only when needed, and ask the engine for more recovery blocks if there are not enough.
- [x] Extract with `unrar x` or `7z x`: multi-volume and nested archives
- [x] Clean up archives and par2 files, then move the result to the category folder. If a name is already taken, add a suffix.
- [x] Save each stage's output to `job_log`, and make history entries
- [x] `GET /api/history`, `POST /api/history/{id}/retry`
  - [x] `GET /api/history`, `DELETE /api/history/{id}`
  - [x] `POST /api/history/{id}/retry`
- Open from T5 (engine integration), to fix before the M3 merge:
  - [x] `store.RequeueJob` does not reset `started_at`; after a restart a retried job counts its duration from the first run.
  - [x] Tests missing: retry repair/extract, pause before `Process` enters a stage, then restart; a load failure after requeue that restores the history entry.
  - [x] Undoing a download retry leaves the missing bits that `RequeueJob` cleared.
- [x] `/api/categories` CRUD (name, output folder). No default priority: jobs have no priority field and `docs/api.md` has none (decided 2026-11-24, see `docs/postproc.md`)
  - [x] Store methods to create, update and delete categories. Until then the M2 API tests insert categories with raw SQL (`internal/api/helpers_test.go`); switch them to the new API.
- Carried over from the M2 review (accepted, low impact):
  - [x] `ReloadServers` reads the stored server status before it takes the engine mutex; a 481 that arrives during a reload can be reset once, costing one extra failed login.
  - [x] Only 502 at greeting counts toward failing a server; an account that answers DATE but sends 502 on every BODY cycles between unreachable and usable.
  - [x] If the rollback `DeleteJob` in `AddNZB` also fails (two store failures in a row), a stored job stays outside the queue until the next start; it is only logged.
  - [x] `store.SaveProgress` cannot clear a stored `FileSize` (0 means "keep"); after a reset of a vanished file the old size stays stored. Harmless today, but give the store a way to clear it.
  - [x] Rework the engine's recovery path for files that vanish, are replaced or fail to fsync while a job runs (`internal/engine/recheck.go`, `finish.go`). Six review rounds in M2 kept finding edge cases there, none in the normal download path. Prefer a simpler design (for example: pause the job with a warning and reset it on resume) over more patches. Known gaps:
    - A file replaced by a same-size copy at the moment it completes is not reset (`fileDone` detaches the writer before the recheck can compare it).
    - A file whose close failed while its job was finishing can end "completed" without a re-download (`lostOnDisk` ignores `unsynced`).
    - A failed checkpoint fsync is retried; on Linux the retry can report success for lost pages, and the bits get saved. Treat it like a failed close.
    - The replaced-file and `unsynced` reset behaviour has no tests yet.

**Done when:** (met: `TestPostProcE2ECleanDownload`, `TestPostProcE2ERepairWithMissingArticles`, `TestPostProcE2E7zExtraction`, `TestPostProcE2ERarExtraction`, `TestPostProcE2EFailedRepair`) end-to-end tests cover these cases:
- A clean download
- A corrupted download that par2 repairs
- Extraction of a 7z archive and of a rar archive

Tests whose tool is not installed are skipped. A failed repair leaves the job `failed` with a readable log.

---

## M4: Indexers and search (`feat/m4-search`)
- [x] `indexer`: Newznab client
  - [x] Read `caps` (search types, categories) and cache it
  - [x] `search` / `tvsearch` / `movie` / NZB download
  - [x] Timeouts per indexer, redact the API key in logs
- [x] `/api/indexers` CRUD plus `POST /api/indexers/{id}/test`, which returns the caps
- [x] Query parser (spec in `docs/search-syntax.md`):
  - [x] Free text, `"phrase"`, `-exclude`
  - [x] `size:`, `age:`, `cat:`, `res:`, `codec:`, `group:`, `indexer:`
  - [x] `sXXeYY`, `season:`, `ep:`, `imdb:`, `year:`
- [x] Release-name parser: resolution, source, codec, HDR, audio, group, season and episode, year
- [x] Fan-out:
  - [x] Search all indexers at the same time, map the query to Newznab parameters by each indexer's caps, filter the rest locally
  - [x] Report errors per indexer
- [x] Dedupe: normalized title plus size within ~1%, merged into one result that keeps every source
- [x] Ranking (relevance from term match, completeness, grabs and age), sorting options, facets
- [x] Result cache with a TTL, search history, "already downloaded" / "in queue" flags (saved searches: `GET /api/search/saved` returns `[]` until the UI can save one, see the D1 deferred list)
- [x] `POST /api/search`, `GET /api/search/{id}`, `POST /api/search/grab` (fetch the NZB, then queue it)

Phase A (merged): `docs/search-syntax.md`, `docs/search.md`, Newznab (verify) items resolved, stubs for `indexer`, `search` and the store, migration `0002_search.sql`. Decisions: a search run and the indexer response cache live 15 min after last use (max 50 runs), caps are cached 24 h in SQLite; 15 s timeout per indexer, no setting; grab falls back to the next source on its own, `search` returns NZB bytes and the API handler queues them; `source:`, `hdr:` and `audio:` operators added because the D1 UI offers them.

**Done when:** (met: table-driven tests in `internal/search` for every operator and for release names, `Service` fan-out test with a fast, a slow and a failing `httptest` indexer, dedupe/ranking/facet tests, `internal/api/search_e2e_test.go` grab into the queue; final review: ready to merge)
- The parser tests are table-driven and cover every operator.
- Fan-out tests against fake `httptest` indexers include a slow one and a failing one.
- Dedupe and ranking have tests.
- A grab from a fake indexer ends up in the queue.

---

## M5: Web UI integration (`feat/m5-ui`)
Needs D1 and M4. Connects the D1 prototype to the real daemon; the look and the components come from D1 and `DESIGN.md`.
- [x] Real API client in `web/src/api/` behind the same interface as the mock, typed to match the Go DTOs and `docs/api.md`
- [x] Browser auth: decide how the UI gets the API key (it is generated into `<data-dir>/api_key`; every `/api` route except `/api/health` needs it). EventSource cannot set headers, so SSE needs a cookie or another scheme that never puts the key in a logged URL.
- [x] SSE `/api/events` updates the query cache; reconnects after the daemon restarts
- [x] Every D1 screen switched from mock to real data: Queue, History, Search, Settings, status bar, onboarding
- [x] Gaps between `docs/api.md` and the real backend fixed on whichever side is wrong
  - [x] Known from the M2 merge (M2 was built against the first draft): download settings route, NZB item texts, URL job naming, server test connection count, paused-state and `job.updated` payload checks — aligned on `fix/m2-api-contract`.
  - [x] Testing a saved server while the engine downloads from it opens the full configured count on top of the engine's connections; at the provider's limit the test reports too-many-connections (stored as unreachable) and the engine's pool backs off. Count the engine's open connections, test only the remainder, or keep the stored status on too-many-connections.
- [x] Show a job that the engine paused because its files changed on disk (folder removed, file replaced, failed fsync or close). Today the warning is only in its job log; the queue and status bar need a field or warning kind in `docs/api.md` (from the M3 engine rework).
- [x] A job that failed because of damaged articles and no par2 cannot be fixed by "Retry download": `RequeueJob` clears only the missing bits, so the damaged segments still count as done and the retry fails the same way. Either track damaged bits per segment or do not offer "Retry download" for this failure (from M3).
- [x] States that only real data shows: slow indexers, real NNTP errors, large queues (500+ jobs), long-running post-processing
- [x] Search UI against the M4 grammar: `queryText.ts` accepts other digit counts for `sXXeYY` than `docs/search-syntax.md`; the mock's problem messages differ from the fixed texts; drop the "Try another source" action (grab falls back on its own); grab status codes 404/503/500 are only in `docs/search.md` so far, add them to `docs/api.md` (from M4 Phase A)
- [x] A result with no post date is sent as `"0001-01-01T00:00:00Z"` (`internal/api/convert.go`); make `publishedAt` nullable in `docs/api.md`, the DTO and `types.ts` (M4 final review)
- [x] The mock layer stays for UI development and tests (`VITE_API_MOCK=1`)

Phase A (merged): `docs/ui-integration.md` (auth decision, contract gaps C1–C5, G1–G6, U1–U12, task breakdown T1–T11), `docs/api.md` updated, stubs for `/api/session` and `/api/settings/paths`, the real-client skeleton. Decisions (2026-11-26): browser auth is option A, the API key traded once for a stateless HMAC session cookie (HttpOnly, SameSite=Strict, `Path=/api`) plus `http.CrossOriginProtection`; the cookie lives 30 days, fixed, not extended by use; no `X-Forwarded-Proto` trust (M6 documents the proxy setup); changing `incomplete` with jobs in the queue is 409; for 500+ jobs, T5 first measures the plain list and writes its own windowing only if needed (no dependency); damaged-article failures hide "Retry download" (`retryStages`), no per-segment damage tracking; the D1 deferred items drag-to-reorder, bulk category change and the tablet icon rail are not part of M5 and stay on the D1 list for later.

Wave 1 merged so far: T1 auth backend (`requireAuth`, HMAC session cookie, `/api/session`, `http.CrossOriginProtection` with a JSON 403), T4 real client, login screen, auth gate, SSE session probe (checked only against the mock; the real daemon is T11), T9 mock answers like the daemon (`?mock=logged-out`, `?mock=job-paused`). Decisions (2026-11-26): no vitest for now (it would be a new dependency; T4 keeps its decision logic in pure functions, see "Later"); the login screen keeps its own short error text because the hint is already below the field; the logout button goes into Settings (T8); `GET /api/history` with a `limit` outside 1–200 is 400 as `docs/api.md` says (T3); `docs/api.md` follows Go for the NZB URL error text ("HTTP 404 Not Found.") and `speedLimit` 0 (= no limit), and gets the 403 origin text and the note that the cookie MAC is base64url without padding (doc sync in wave 2).

Wave 2 merged so far: T2 paths API (`GET/PUT /api/settings/paths`, engine `SetPaths`, watcher restart; lock order `pathsMu → cmdMu → ckMu → mu`), T6 history and job drawer (retry from `retryStages`, live post-processing state), T7 search (grammar, grab errors, expired search, slow indexers), T8 settings and onboarding (real texts, Tools section, logout). Decisions (2026-11-26): retry buttons are labelled "Retry download/repair/extract", the last entry of `retryStages` is the main button; no `failedStage` field for now (display only, see "Later"); shared web fixes from the wave 2 reports (no query retries on 4xx in `main.tsx`, `canTogglePause` for verifying/repairing/extracting, `RetryStage` type in `useRetryJob`, mock triggers for a failing indexer, grab 502/503 and an expired search, mock `startedAt` on stage change, mock path checks, mock `tokenize` quotes) go to one follow-up session; doc sync (`docs/api.md`, `docs/ux-flows.md`, `docs/ui-integration.md`) to another, both after T3.

T5 merged: queue, status line, sparkline, engine-paused jobs, add-NZB results by upload order, own windowing above 100 jobs (600 jobs: ~26,850 → ~1,080 DOM nodes, no long tasks). Decision (2026-11-26): the paused-job banner keeps one action ("Resume job") as `DESIGN.md` says; "Show job" goes (the status line already links to the job); done in the shared web fixes session.

T3 merged: nullable `publishedAt`, `pausedReason` and `job-paused`, `retryStages` with 409 (damaged-article failures get no download retry), status counts, per-resource 404/409/500 texts, stage durations, history `limit` 400.

T10 and T12 merged: a saved-server test without a free connection keeps the stored status; router 404/500 texts; no query retries on 4xx; pause in verifying/repairing/extracting; mock triggers `indexer-failing`, `grab-502`, `grab-503`, `search-expired`, `history-no-retry`, `large-queue`, `job-paused`, `logged-out` (listed in `web/src/api/mock/scenarios.ts`). Next: T13 doc sync, then T11 integration check.

T13 and T11 merged: docs synced with the code (no `(M5)` markers left); every screen checked against a running daemon with local fake NNTP servers (plain, TLS with login, connection-limited) and fake Newznab indexers (normal, slow, failing, HTML), at desktop and phone width, light and dark; six bugs found and fixed (TLS on a plain port reported as unreachable, repeated search not recomputing library flags, drawer and repeated/terminal stages, drawer stuck after its job finished, proxy 5xx shown raw, file table overlap at phone width). Event order for a finishing job verified: `job.updated` → `job.removed` → `history.added`. Real-account check by the user (2026-11-27): login with the API key, a real news server (Eweka) and a real indexer added and tested, search and grab work, the download runs. The release landed in the completed folder, and the daemon log of a run with search and grab has no `apikey` (`grep -c apikey` = 0; at the default level a successful search or grab writes no log line, requests are logged at debug, so this covers startup only; redaction of indexer errors is covered by the `indexer` tests).

**Done when:** (met: `make build`, `make lint` and `make test` green; T11 checked every screen against a running daemon with fake NNTP and Newznab servers at desktop and phone width, light and dark, against `DESIGN.md`; the user checked login, a real Eweka server, a real indexer, search, grab and download on 2026-11-27; final review plus one re-review: ready to merge) `pnpm -C web build`, type-check and lint pass. Every screen works against a running daemon with a real server and indexer, has been checked in the browser at desktop and phone width, and still matches `DESIGN.md`.

---

## M6: Packaging and docs (`feat/m6-packaging`)
- [ ] Multi-stage `Dockerfile` whose runtime image includes `par2`, `unrar` and `7z`
- [ ] `docker-compose.example.yml`
- [ ] `docs/search-syntax.md`, `docs/architecture.md`, README with setup steps
- [ ] Release build: version flag via ldflags

**Done when:** `docker build` succeeds. The container starts, serves the UI and can complete a download against a configured server.

---

## Later (not scheduled)
- Job names: the character filter exists twice (`internal/api/nzb.go` `nzbName` and `internal/engine/jobs.go` `displayName`); let the API strip only path and extension and leave filtering to the engine. `engine.AddRequest.Name` is set only by tests (M3 re-review)
- Engine: the `RetryJob` race fix (history entry read under `e.mu`) has no deterministic test (M3 re-review)
- Post-processing: a retried extract starts at `extracting` without par2, so damaged copies a repair left behind are moved as content (M3, documented in `docs/postproc.md`)
- Engine: after a restart, a recovery volume finished before the restart also counts as owned by post-processing, so an external deletion of it goes unnoticed (M3 final review fixes)
- Post-processing: a nested archive, or one renamed by par2, whose path contains `*` or `?` fails the job in `extracting`; rename the set before extracting or use 7z `-spd` (M3 final review)
- Post-processing: a crash between `claimDest`'s `Mkdir` and `SetOutputPath` leaves an empty `<name>` folder in the category folder; the resume claims `<name>.2` (no data lost; M3 final review)
- Post-processing: a crash while deleting the source of a cross-filesystem folder move leaves a leftover that resume copies again as `<name>.2` (M3 T3, accepted)
- Detect a same-size file replaced while the daemon was stopped (startup checks only the size; M3 engine rework)
- Search: the run cache does not notice a newly enabled indexer until the run expires (M4 Phase A review)
- Search: job names are cut to 255 bytes but result titles to 512; the facet "1 to 5 GB" writes an inclusive range while the bucket is half-open; whether `imdb:… s02` without words counts as "no words" and whether history stores the trimmed query are open; `ep:0` with a season gives `S02E00` (M4 Phase A review)
- Search: `facets.go` has its own `facetOpnorm` beside the query parser's normalization, and `facetAdd` is an awkward generic helper; merge and simplify (M4 T6)
- Release names: a bare `X-Men` gives group `Men`, `Blade.Runner.2049.1080p` gives year 2049, `S01E02-E03` at the end gives group `E03` (M4 T4, documented in `docs/search.md`)
- Indexer client: the API key is matched only literally and case-sensitively when cleaning `DetailsURL`/GUID; also match its percent-encoded and upper-cased forms. `Item.GUID` is neither sanitized nor capped (M4 T2 review)
- Indexer client: `us-ascii`/`utf8` charset labels and a Content-Type charset without an XML declaration are rejected; RFC 822 zone names other than GMT/UTC (EST, PST, …) parse as offset 0; a raw `.nzb.gz` without `Content-Encoding` is `ErrNotNZB` (M4 T2 review)
- Indexer tests: `TestSearchRejectsOrCleansRawBytes` can pass vacuously; require exactly one item in the success branch (M4 T2 review)
- Search service: keeping an unchanged indexer status reads then writes it (small race); add a store method that sets only `last_search_at`. Disabled indexers can still be retried inside a live run (M4 T7 review)
- Search service: a result can pick up older `ReleaseNames` than a concurrent GET, so `inQueue` flickers until the next GET; `Snapshot(id)` builds the snapshot twice when the flags changed; the response cache has no size bound (only TTL and 50 runs) (M4 T7 review)
- Search service: `Grab` and `RefreshCaps` are outside `Run`'s WaitGroup, so in a short window during shutdown they return `context.Canceled` instead of `ErrNotRunning`; a dial timeout just before our deadline shows as "Could not reach" instead of a timeout; the review fixes in `ec32b74` have no regression tests of their own (M4 T7 review)
- Indexers: `SetIndexerStatus` and `SetIndexerCaps` (`internal/store/indexers.go`) match only the id, so a search or test that started before the user changed the URL or key can save a stale status, or caps of the old URL that are then used for 24 h; match the stored URL/key too (M4 final review)
- Shutdown: `POST /api/indexers/test` (15 s) and the `/api/nzb` URL fetch can outlive the 10 s shutdown timeout in `main.go`, so a SIGTERM during a hanging test exits with an error (M4 final review)
- Grab: the suggested category is checked only after the NZB is downloaded (`internal/api/search.go`); a renamed category costs one indexer download before the 400 (M4 final review)
- M4 final review nits: the grab rate-limit message promises a retry time although grabs set no backoff (`service_grab.go`); a cancelled client request on an indexer test ends as 500 with an ERROR log (`isIndexerOutcome`); `indexer.Caps.Supports`/`HasCategory` are used only by tests and duplicated in `plan.go`; a stored indexer API key cannot be cleared (empty means keep); `docs/api.md` does not mention the 400 for `;` in an indexer URL
- Web unit tests: decide on a test runner (vitest would be a new dev dependency) and test the pure auth/SSE/cache helpers from M5 T4 (`afterProbe`, `isFinished`, `isUnauthorized`, `createAuthStore`)
- Paths (M5 T2): moving `incomplete` leaves the files of failed history jobs in the old folder (a retry downloads again or fails, `deleteFiles` misses them); a job already in post-processing still ends in the old `completed` folder; `freeSpace` runs under `e.mu` and `report()` can show the old folder's free space for about a second; `within` does not resolve symlinks; nested-folder errors always name `completed`
- Job detail (M5 T6): no `failedStage` in `JobDetail`, so "Failed while …" uses the last stage in `stages`; the file table overlaps the Kind column at phone width (`FilesSection.tsx`, check in T11)
- Search UI (M5 T7): the expiry banner's icon wraps on phone; "Results from the other 1 indexer" wording; the skeleton stays under the banner when a search without results expires
- Settings (M5 T8): editing a saved server or indexer and testing before saving needs the password/key again (test with `{id, input}`); daemon 400 texts show at the top of the form instead of at the field; the UI requires an API key for a new indexer, the daemon does not; no upper bound for the speed limit; the host check accepts `host:abc`; `['tools']` belongs in `queryKeys.ts`
- Windowed queue (M5 T5): content above the table that changes height shifts the rendered rows until the next scroll; measured row heights are not reset after a rotation or resize; rows outside the window are missing for Tab, Ctrl+F and screen readers (no `aria-rowcount`); a row scrolled out of view loses checkbox focus and its open menu; a minor animation-frame cleanup
- Engine (M5 T3): `pausedReason` lives in memory only (a column needs a migration), so after a restart an engine-paused job looks user-paused; `RetryStages` does not check that post-processing is wired in; jobs that `failUnloadable` fails again publish `history.added` without `Damaged`; the engine-pause tests rely on a slow fake server catching the download in flight (5/5 and 3/3 green, watch for flakes)
- Server test (M5 T10): only the 400 greeting keeps a saved server's status; a provider that answers 502 at its connection limit still marks the server `unreachable`. The router's 405 is still a bare "method not allowed"
- Web (M5 T12): a 409 when a job moves from extracting to cleaning between click and PATCH says "The job is no longer in the queue."; the mock always reports paths as writable; a resume in the middle of a download overwrites the downloading stage's start time in the mock
- M5 T11 findings: indexer HTTP errors such as 404 or 500 read "Could not reach X."; the queue has no select-all (hurts with 500 jobs); a server created in onboarding after a passing test stays "Not tested"; "N par2 volumes are held back" still shows on completed jobs; the status line keeps the last speed while offline; two servers can share a priority; the mock never repeats stages and has no final stage entry; on phones the "held back" badge is hidden while the note above the table still mentions it
- M5 final review: the watch folder is not checked against incomplete and completed (`internal/engine/paths.go`); the queue check cleans the old path but the `moved` check does not; `requireAuth` reads only the first `downstream_session` cookie, so a stale one in front shows the login again; the ETA counts the bytes of paused jobs; nits: `MkdirAll` runs under `cmdMu` without `ctx`, the 403 text is inline in `api.go`, the `damaged_segments` `EXISTS` runs per history row, `POST /api/session` has no rate limit
- M5 review fixes: a job that ends through `failJob` loses finished bits that were not saved yet, so the saved damaged count can be ahead of the saved bitmap (no effect, the download retry is refused anyway); without post-processing a completed job's output stays under `<incomplete>/<dir>`, so delete-with-files always keeps it; no store unit test of its own for `FinishJobWithDamage`; `engine/doc.go` still names `store.FinishJob`; the web JS chunk is 513 kB, over Vite's 500 kB warning
- M5 re-review: on the `failJob` path a periodic checkpoint that took its snapshot before a late damaged delivery can save its older count after `FinishJobWithDamage` (`failJob` does not take `ckMu`), so a download retry that cannot help may be offered in that narrow window; damaged counts of untrusted files are saved while their done bits are not (matters only for counting on a later repair retry); the damaged-flag tests rely on in-order pipelined answers (stable 15/15, timing-dependent by design)
- RSS watchlists that grab automatically
- A SABnzbd-compatible API for Sonarr and Radarr
- Notifications (ntfy, Discord, email)
- Renaming obfuscated files using par2 hashes
- Unpacking while the download is still running
- Archive password lists
