# Roadmap

Each milestone is built on its own branch, `feat/m<N>-<slug>`, and merged into `main` once every box under "Done when" is ticked. Tick tasks off (`[x]`) as you finish them, in the same commit as the work.

**Status:** M0 to M8, D1 and D2 are merged; M9 shipped release 0.0.1 (`ghcr.io/bhuaysan/downstream:0.0.1`, amd64 and arm64). M10 (production hardening: CI on every push, `tini` and `tzdata` in the image, `trusted_proxies`, slow-body-safe login, shutdown grace period, persisted engine pause reason) is merged; it shipped release 0.0.2 (`ghcr.io/bhuaysan/downstream:0.0.2`, amd64 and arm64). M11 (review fixes from a whole-codebase review of 0.0.2) is merged and ships release 0.0.3. M12 (block accounts: usage per server, a quota that stops a used-up backup) is merged and ships release 0.0.4. The daemon starts and serves the UI; the protocol layer (`nzb`, `yenc`, `nntp`, `nntptest`), the download engine (`store`, `engine`, queue/server/status/SSE API) and post-processing (`postproc`: par2 verify/repair, unrar/7z extraction, cleanup and move; history, categories and tools API), and indexers and search (`indexer`, `search`; Newznab client, query and release-name parsers, fan-out, dedupe/ranking, indexer and search API) are on `main`; the D1 UI prototype runs on mock data (`VITE_API_MOCK=1`) with `DESIGN.md` and the final `docs/api.md`. The web UI runs against the real daemon (browser login with a session cookie, every screen on real data, the mock stays for UI work). Downstream ships as a container image (`make docker`, `docker-compose.example.yml`) with `par2`, `unrar` and `7z`, and `--version` reports the git version. M7 adds the SABnzbd API for Sonarr and Radarr (from the Later list), and M8 adds a login with user name and password that can be switched off. **D2** redesigns the whole web UI as "Fjordkarte" (Fjord and Papier themes, top bar, run bar and queue sheet, every page, motion, disjunctive facet counts, a `devstack` for checking the UI on a real daemon). D1 left a few deferred items, listed under D1.

**Next:** M11 (fixes from the whole-codebase review of 2026-11-29) is entered below and not started. Its scope was agreed with the owner on 2026-11-29; it ends with release 0.0.3. After it comes M12 (block accounts: usage counter and quota per server), agreed on 2026-11-30, which ends with release 0.0.4.

Open **(verify)** items in `docs/specs/` must be checked during the milestone that uses them (M1: NZB link, resolved; M3: par2 exit codes, par2 output text, 7z password flag, resolved; M4: Newznab error codes and subcategories, resolved).

**Order:** M0 first. Then the backend milestones M1 → M4 run in sequence, and the design track **D1** runs in parallel to them in its own worktree (branch `feat/d1-ui-design`). M5 connects the D1 prototype to the real API and needs both D1 and M4. M6 came last of the scheduled milestones; M7 and later come from the Later list. D2 redesigns the web UI on top of M7.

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
- [ ] Deferred from the D1 code review, not part of M5 (decided 2026-11-26), to build later:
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

Built in Phase A and tasks T1–T13, design note `docs/ui-integration.md` (auth decision, contract gaps, task table):
- Auth (T1, T4): the API key is traded once for a stateless HMAC session cookie (`downstream_session`, HttpOnly, SameSite=Strict, `Path=/api`, 30 days, not extended by use); `http.CrossOriginProtection` guards every non-safe `/api` route with a JSON 403; a present `X-Api-Key` header decides alone; login screen, auth gate, SSE session probe.
- Daemon (T2, T3, T10): `GET/PUT /api/settings/paths` with runtime apply (engine lock order `pathsMu → cmdMu → ckMu → mu`); nullable `publishedAt`, `pausedReason` and `job-paused`, `retryStages` with 409, status counts, plain 404/409/500 texts; a saved-server test without a free connection keeps the stored status.
- UI (T5–T8, T12): every page on real data, own windowing above 100 jobs (600 jobs: ~26,850 → ~1,080 DOM nodes), no query retries on 4xx, logout in Settings. The mock answers like the daemon (T9) and has `?mock=` scenarios, listed in `web/src/api/mock/scenarios.ts`.
- Checks (T11, T13, review): every screen against a running daemon with fake NNTP/Newznab servers (six bugs fixed); docs synced; whole-branch review (one blocker: delete-with-files kept the files when no paths were saved, fixed) and one re-review.

Decisions (2026-11-26/27): no `X-Forwarded-Proto` trust (M6 documents the proxy setup); changing `incomplete` with jobs in the queue is 409; damaged-article failures get no "Retry download" (no per-segment damage tracking); retry buttons read "Retry download/repair/extract", the last `retryStages` entry is the main one; the engine-paused banner has one action ("Resume job"); the login screen keeps its own short error text; no web test runner yet (vitest would be a new dependency); the D1 deferred items (drag to reorder, bulk category change, tablet icon rail) were not part of M5.

**Done when:** (met: `make build`, `make lint` and `make test` green; T11 checked every screen against a running daemon with fake NNTP and Newznab servers at desktop and phone width, light and dark, against `DESIGN.md`; the user checked login, a real Eweka server, a real indexer, search, grab and download on 2026-11-27, and the daemon log had no `apikey`; final review plus one re-review: ready to merge) `pnpm -C web build`, type-check and lint pass. Every screen works against a running daemon with a real server and indexer, has been checked in the browser at desktop and phone width, and still matches `DESIGN.md`.

---

## M6: Packaging and docs (`feat/m6-packaging`)
- [x] Multi-stage `Dockerfile` whose runtime image includes `par2`, `unrar` and `7z`
- [x] `docker-compose.example.yml`
- [x] `docs/search-syntax.md`, `docs/architecture.md`, README with setup steps
- [x] Release build: version flag via ldflags

Built in T1 (Docker, version, container e2e) and T2 (docs):
- Image: Node 24 and Go 1.26 build stages, runtime `debian:13.8-slim` with `non-free` for RARLAB `unrar` (Alpine only has `unrar-free`/`unar`, which cannot open every RAR5 set), plus `par2`, `7zip` and `ca-certificates`; static `CGO_ENABLED=0` binary; runs as non-root, `/data` volume, port 8080; about 156 MB.
- Compose: runs as `${DOWNSTREAM_UID:-1000}:${DOWNSTREAM_GID:-1000}` from `.env`, so data and downloads stay owned by the host user; volumes carry `:z` for SELinux.
- `make build` and `make docker` set `main.version` from `git describe`; `make e2e` runs `test/e2e` (build tag `e2e`, `--network host`, the host user's uid, needs a rootful Linux Docker); `make lint` also lints the tagged package.
- Docs: README rewritten (Docker and source setup, first run, folders, config, reverse proxy), `docs/architecture.md` new, `docs/search-syntax.md` checked against the parser.

Decisions (2026-11-27): no separate plan session (four items, contract fixed in the briefs); no HEALTHCHECK (the image has no curl); the README gives no rootless instructions because rootless engines were not tested.

**Done when:** (met: `make docker` builds the image; `TestContainerDownload` (`make e2e`) starts it, checks `--version`, finds `par2`, `unrar` and `7z`, loads the UI and its JS asset, adds a server and an NZB through the API and compares the SHA-256 of the completed download on the host; `make test` and `make lint` green; whole-branch review plus one re-review: ready to merge) `docker build` succeeds. The container starts, serves the UI and can complete a download against a configured server.

---

## M7: SABnzbd API for Sonarr and Radarr (`feat/m7-sabnzbd`)
Taken from the Later list on 2026-11-27. Sonarr, Radarr, Lidarr and Prowlarr can add Downstream as a "SABnzbd" download client. Only the modes they call are built; the reference is [docs/specs/sabnzbd.md](docs/specs/sabnzbd.md), written from the Sonarr, Radarr, Prowlarr and SABnzbd 4.5.5 source.

Decisions (2026-11-27):
- Served at `/api` itself when a `mode` parameter is present, so the *arr URL base stays empty. Errors there follow SABnzbd (HTTP 200 with `status: false`), not the REST conventions.
- A separate **SABnzbd key**, generated and stored in SQLite, is the only key this endpoint accepts. It is shown in Settings and can be regenerated. The main API key stays out of URLs. The SABnzbd key can add NZBs and list and remove jobs, nothing else.
- Deleting from the SABnzbd history **archives** the entry: it leaves the SABnzbd history but stays in Downstream's own history. `del_files=1` only removes what is left in the incomplete folder, never the completed output.
- An unknown category on add is refused with a plain error instead of SABnzbd's silent fall-back to Default.
- Jobs from this API keep the sources `upload` and `url`; no new source value.

Tasks:
- [x] Contracts (main): `docs/api.md` (SABnzbd key routes, the `/api?mode=` exception to "never a key in a URL"), migration `0003` (`history.archived_at`), store stubs (SABnzbd key, archive, history by offset without archived entries), handler stubs in `internal/api/sabnzbd.go`, router
- [x] Store: SABnzbd key (created on first read, regenerate), archive history entries, history page by offset that skips archived entries; Downstream's `GET /api/history` keeps listing archived entries
- [x] SABnzbd handler (`internal/api`): auth and error texts, `version`, `get_config`, `addfile`, `addurl`, `queue` (list, `name=delete`), `history` (list, `name=delete`), state and field mapping exactly as in the spec; `GET /api/settings/sabnzbd` and `POST /api/settings/sabnzbd/key`
- [x] Retrying an archived failed job from Downstream's history works after `del_files=1` removed its incomplete folder (downloads again from scratch)
- [x] Web UI: Settings section for Sonarr, Radarr and Prowlarr (URL to enter, the SABnzbd key with copy and regenerate, category hint); `types.ts`, real client and mock
- [x] README: connecting Sonarr, Radarr and Prowlarr (URL, key, category, remote path mapping for containers, root folder not inside the completed folder)
- [x] Compatibility check against real Sonarr, Radarr and Prowlarr containers with fake NNTP and Newznab servers (2026-11-27: Sonarr 4.0.20 and current linuxserver Radarr and Prowlarr images, host network, a throwaway harness with `nntptest` and a fake Newznab feed of two The Expanse releases)

**Done when:** (met: `make test` and `make lint` green; the download-client Test passes without warnings in Sonarr, Radarr and Prowlarr; in Sonarr a grabbed release downloaded, was imported to `/tv/The Expanse/Season 1/` and left the SABnzbd history while Downstream's history kept it, and a release with missing articles arrived as `downloadFailed` with Downstream's failure text; Prowlarr sent an NZB that completed in category `tv`; the daemon log had no `apikey`; one full review and one re-review, no blockers left) `make test` and `make lint` green. Table-driven tests pin every response shape and status mapping in the spec, including empty lists, a wrong or missing key, an unknown mode and category, and `timeleft` over a day. Against real Sonarr and Radarr containers: the Test button passes without warnings; a release grabbed from a fake indexer downloads, is imported and disappears from the SABnzbd history while it stays in Downstream's; a failed download is reported as failed in Sonarr. Prowlarr's Test button passes and it can send an NZB. The query string with the key never appears in Downstream's log. Whole-branch review plus one re-review.

---

## D2: Redesign "Fjordkarte" (`feat/d2-workspace`)
Started on 2026-11-27. Replaces the D1 terminal look of the whole web UI with the direction chosen by the owner: visual world "Fjordkarte" (dark theme "Fjord", light theme "Papier") and layout "Laufleiste". The direction contract is in `.impeccable/surfaces/web-src-router-tsx.md`. The approved prototype is `.impeccable/reference/d2-prototype/` (static HTML with synthetic data; `start.html` lists every screen and state). It was approved on 2026-11-27. The UI keeps running on real data the whole time; the mock stays.

Touches `web/`, `DESIGN.md`, `PRODUCT.md`, `docs/ux-flows.md`, `docs/api.md` and `.impeccable/`. Backend changes only where a gap below needs one. Not part of D2 (decided 2026-11-27): the D1 deferred items (drag to reorder, bulk category change, tablet icon rail, real grids for screen readers, saving a search).

**Phase A: prototype against the contract** (done 2026-11-27). Almost everything the prototype shows is in `docs/api.md` already. Mapping and gaps:
- Covered without changes: run bar (`Status`: speed, ETA "queue done in", warnings, free space in the top bar; current job and counts from the queue), Queue counts, job detail (stage timings, articles per server, `missingArticles`, held-back par2 files, log, pause/resume/move/delete), History (filters, `failedCount` for the badge, failure reason, raw tool output, `retryStages`, output path; the average speed is size over the downloading stage's duration from `JobDetail.stages`), Search (indexer states with retry, `problems`, expired search, recent searches, sort, duplicates from `sources`), Settings, onboarding (caps summary), login.
- Shown differently than in the prototype, no API change: post-processing progress as a percentage (`stageProgress`) instead of "12 of 31 blocks" / "4 of 5 archives"; the result line reads "N results · K duplicates merged · X of Y indexers answered" without "of M" and "hidden by -word" (the daemon filters before it counts); no "Paused at 21:40" in the run bar (no pause time in `Status`); a server test says how many connections opened, without the duration.
- Not in the prototype, kept in the new look: Settings "Apps" (SABnzbd key for Sonarr, Radarr and Prowlarr, from M7), Settings "Tools" (inside Downloads as in the prototype), Log out, the NZB drop overlay, the shortcuts dialog.
- Removed with the D1 shell, as in the prototype: the status line with its speed sparkline, the speed chart on the Queue page, the job-detail drawer (the detail is a column on the Queue page and an inline panel in History).
- **Gap 1, facet counts** (decided 2026-11-27: build it, T9): the prototype counts each filter group without its own selection, so a second resolution or indexer can be ticked next to the first. The daemon counts over the filtered results (`docs/search.md`, Facets), so after `res:2160p` every other resolution disappears. Fixing it changes `internal/search/facets.go`, `docs/search.md` and the mock (tests first).
- **Gap 2, segment strip** (decided 2026-11-27: not in D2, moved to Later): the prototype's per-file strip (40 cells, coloured by server, "missing, being repaired") needs per-segment data that the API does not send, and the server per segment is not stored. Without it, each file shows a single depth band from `doneBytes`/`sizeBytes`.
- **Gap 3, font** (decided 2026-11-27): Albert Sans (SIL OFL) is self-hosted as `web/src/assets/fonts/albert-sans-latin-wght.woff2` (Fontsource variable build, latin, weight axis) with `OFL-AlbertSans.txt`; both are added. T1 wires it in and removes Schibsted Grotesk and Fira Code.

**Tasks** (one session each after T1 and T2; T3–T7 can run in parallel):
- [x] T1 Foundation: Fjord and Papier tokens as CSS variables and Tailwind theme (colours, Albert Sans with tabular numerals, the five type sizes, radii 8/6/4, one shadow, motion), dark by default and following the system with a remembered toggle; base components in `web/src/components/ui/` restyled; `DesignPage` updated
  - T1 decisions (2026-11-27): the three-way theme toggle (System, Light, Dark) stays instead of the prototype's single button, so the system setting can be chosen again; the new `edge` token (Fjord #798496, Papier #777b80) borders fields and switches, because the hairline is under 3:1; in Papier the done, wait, mid, far and on-frost values were changed for WCAG AA, and the Papier mid band step stays at 2.19:1 against its track, so every depth band shows its percentage as text next to it.
  - Left for T2–T7 by T1: `cn()` does not merge classes, so a caller's size can lose to the component default (compact filter fields render at 40 px); selected and pressed states differ only by the `rise` fill and need a cue that is not colour; a badge on a hovered or selected row loses its fill; the proportional query field may move the caret off the highlighted text (T3); frost is still used for things that are not running (query bar, onboarding step dot, links, active chips); tinted boxes should become `Notice`; release attributes should be a muted line instead of badges; the toast region must sit above the run bar (T2); the `warn`, `ok` and `danger` tones of `ProgressBar` look like `muted`.
- [x] T2 Shell: 48 px top bar (wordmark, segmented navigation with running and failure counts, free space, connection, theme, "Add NZB"), floating run bar on every page (pause all, state, current job over its depth band, speed, queue summary, "Open queue", server and disk warnings), queue sheet that pulls up from it (also hosts Add NZB), phone tab bar, offline banner with read-only last-seen data; replaces `AppShell` rail and `StatusLine`
  - Layout contract for T3–T7: `<main id="main">` is a flex column without padding; each page sets its own horizontal padding (32 px, 16 px on the phone) and ends every scrolling column with `pb-(--shell-bottom)`; anything sticky at the bottom uses `bottom-[var(--runbar-clear)]`; the phone breakpoint is 760 px (`max-[759px]:` / `min-[760px]:`, not `md:`); a side column is a page grid such as `grid-cols-[288px_minmax(0,1fr)]`, sticky at `top-(--shell-top)` with one `border-r border-hair`, and the window scrolls (no inner scroll container); offline, `<main>` is `inert` and content is not dimmed. `cn()` now resolves Tailwind conflicts (later class wins), so callers can override component sizes. Add NZB lives in `components/AddNzbForm.tsx` inside the queue sheet.
  - T2 decisions (2026-11-27): the narrow top bar drops free space below 1280 px, the connection word below 1000 px and section icons below 920 px (the prototype has no steps here). The shortcuts dialog gets a visible entry in Settings (T6). The speed limit ("limit X") returns in the run bar's speed (T8). On the phone the theme toggle leaves the top bar and lives in Settings (T6 adds the Settings entry, T8 removes it from the phone top bar). `Status.speedHistory` stays in the API for now (Later).
  - Left by T2: a drop or pasted link while the Add NZB form is open resets the form instead of adding to it; a toast can cover the right end of Settings' unsaved-changes bar (T6); `LoginPage` and `OnboardingPage` still show the D1 `~/downstream` brand, and the login hint breaks into columns because the `Field` hint is a flex row and inline `<code>` becomes flex items (T7).
- [x] T3 Search: filter column (Category, Resolution, Source, Codec, Size range, Indexer with states), 64 px query field with syntax highlighting and the syntax list, result facts and sort, results table with parsed attributes and Grab/state, every notice state (timeout, still searching, expired, query problems, all failed, no results with removable operators), idle page with recent and saved searches, filters as a bottom sheet on the phone
- [x] T4 Queue and job detail: job list with depth bands and state words, detail column (stage route, facts, articles by server, files, log, actions, engine-paused notice), list/detail switch on narrow screens, empty queue with drop zone, all-paused notice
- [x] T5 History: filter column (status, category, name), table with inline detail (stage route, reason, retries, tool output, facts, copy path, delete with files)
- [x] T6 Settings: section navigation with counts, servers, indexers, categories, paths, downloads with tools, Apps (SABnzbd), log out; inline editors with the unsaved-changes bar and test results
- [x] T7 First run and login: steps welcome, server, indexer, done; API key split from a pasted indexer URL; login states
  - T3–T7 decisions (2026-11-27): the search filter column keeps HDR, Audio, Group and Age beside the prototype's groups (the D1 page had them); a side column that is taller than the window (search filters, the queue's job detail) may scroll on its own while sticky, which amends the layout contract; `components/ui` changes from T3: `Tr` selected rows get a leading bar, `Badge` keeps its fill and gets an edge, a pressed `Chip` starts with a check mark, `ProgressBar` tones end in done, wait and fail, `State` has `wrap`; T7's `Field` shows hint and error together (error first) as a text block, and `Input` takes a `ref`; Settings categories show post-processing as a word; the settings save bar sits inside the form, so neither run bar nor toast covers it; the queue detail refetches on a `job.updated` that moves the download, at most every 5 s, because the event carries no file data.
  - Done in a T4 follow-up (9f945dd, d36add6): delete `JobDetailDrawer`, its `jobDetail/` pieces and the `fromHistory` path of `DeleteJobsDialog` (no longer used); export the warning order from `shell` instead of copying it in the queue page; fix the stale comments in `RunBar.tsx` and `router.tsx`; give `Button` a `ref`; add `back` and `eye` icons to `ui/Icon` and use them in place of the local SVGs (queue, settings editor, login).
- [x] T8 Motion: a grabbed release travels into the run bar; the queue sheet pulls up from it; short interruptible ease-out elsewhere; everything respects `prefers-reduced-motion`
  - T8 decisions (2026-11-27): a new `--motion-travel` token (460 ms, the prototype's sheet timing) is used for the sheet opening and the grab flight, which is shorter than the prototype's 760 ms so the name does not linger over the run bar; the job detail resets its tab and delete confirmation when the job changes; "limit X" links to Settings › Downloads and is hidden on the phone with the speed column; the phone top bar has no theme toggle.
  - For T10 from T8: `DESIGN.md` records `--motion-travel`, the two enter utilities and that script-driven motion (the grab flight) needs its own reduced-motion check; `enter-reveal` leaves a clip 8 px beyond the element, so a popup inside a History detail or settings editor would be cut off; between 760 and 1099 px the limit text narrows the current job's name; at 1440 px some search rows show "Downloaded" under the Grab button (layout bug).
- [x] T9 Gap 1: facet counts per group without the group's own selection (`internal/search`, `docs/search.md`, mock)
- [x] T10 Finish: browser check of every screen and state against a running daemon with fake NNTP and Newznab servers, at desktop and phone width, light and dark; `impeccable-finish-reviewer`, findings fixed; `DESIGN.md` rewritten from the build with `impeccable-documenter`; `docs/ux-flows.md` and `PRODUCT.md` updated; the D1 reference sketches and the surface brief's "Open" list cleaned up
  - T10a done (2026-11-27): `test/devstack` (build tag `devstack`, never linked) starts fake news servers and indexers and fills a real daemon with jobs in every state; every prototype state was checked against it at 1440, 1024 and 375 px in both themes (disk warnings only with the mock, a small disk needs root); the five finish-review findings and four browser bugs are fixed; the D1 sketches are gone. Decisions: selected rows get a 1 px edge all round instead of T3's leading bar; the connection word hides only between 760 and 999 px (narrows T2's rule); the phone keeps "Connected".
  - T10b done (2026-11-27): `DESIGN.md` and `.impeccable/design.json` rewritten from the build with `impeccable-documenter`, `docs/ux-flows.md` and `PRODUCT.md` updated.
  - Whole-branch review (2026-11-27): no blockers, verdict "ready to merge"; it fixed nothing, so there was no re-review of fixes. Its minor findings and the T10b code notes are in Later.
  - Follow-up `fix/runbar-floor` (2026-11-28): a `bg-page` floor ends the page 12 px above the run bar; the queue summary reads "1/3 active" (active out of active, queued and paused); the top bar no longer shows free space or the connection (reverses the T2 and T10a top-bar decisions). Low disk space stays a run bar warning, a lost connection the offline banner and the run bar's offline state.
  - Follow-up `fix/connection-state` (2026-11-28): the top bar shows the connection again, but only while the event stream is not open (Connecting, Reconnecting, Offline); connected shows nothing, so stale data never looks live. Between 760 and 999 px only its shape shows (as before 3b2299e), and it sits in an always-mounted `role="status"` so changes are announced. The theme choice leaves the top bar below 1000 px (it stays in Settings › Appearance): at 760 px the bar was already 14 px too wide with the Queue count.

**Done when:** every screen and state in the prototype's `start.html` works on real data and matches the prototype and the direction contract, at desktop and phone width, in Fjord and Papier. Keyboard navigation, visible focus, WCAG AA contrast in both themes and reduced motion are checked. No D1 look is left (no Schibsted Grotesk, Fira Code or old tokens). `make build`, `make lint` and `make test` pass. `DESIGN.md` and `docs/ux-flows.md` describe the new UI. Finish review, one whole-branch review and one re-review.

---

## Logo (`feat/logo`, 2026-11-28)
Chevron logo (two down chevrons, `mid` above `frost`) before the wordmark in the top bar, login and first run, and a favicon on a `deep` tile. The Frost Rule in `DESIGN.md` names the logo as its one brand exception. Review: no blockers; the stale `SoloLayout` comment and the favicon stroke note were fixed.

## M8: Login with user name and password (`feat/m8-login`)
Asked for by the owner on 2026-11-28. The web UI logs in with a user name and password instead of the API key, and the login can be switched off in Settings. Apps keep their keys. Contract: [docs/api.md](docs/api.md) "Login"; reasons: [docs/ui-integration.md](docs/ui-integration.md) "Browser auth".

Decisions (2026-11-28):
- Login **off** means fully off: the UI and `/api` need no login. `X-Api-Key` still decides when sent, and the SABnzbd API keeps its own key.
- The **API key stays a login**: the login page offers "Log in with the API key instead". That is the way back in after a forgotten password.
- **First run:** while no login is set up and the install is empty (no server, indexer, job, search, extra category or stored setting), the setup is open without login (as in Sonarr and Jellyfin); its first step sets the user and password, or no login. Installs from before M8 keep the API key login until a user is set up in Settings.
- Passwords are hashed with PBKDF2-SHA256 from the standard library (`crypto/pbkdf2`), so there is no new dependency. A logged-in browser may change the login without the current password.
- The session cookie moves to `v2`, keyed by a random session secret in SQLite plus the API key. Every browser logs in once after the update; changing the login ends all other sessions.
- Failed logins are limited for the whole daemon: 10 per minute, then 429.

Tasks:
- [x] Contracts (main): `docs/api.md` "Login", `docs/ui-integration.md`, store and handler stubs, router
- [x] Store: login settings and session secret in the settings table (no migration)
- [x] API: password hashing, cookie v2, `requireAuth` with the login mode, `GET /api/auth`, `POST /api/session` with user and password, `POST /api/setup/login`, `GET`/`PUT /api/settings/login`, failed-login limit
- [x] Web UI: login page (user and password, API key link), first-run step "Login", Settings section "Login" with the warning for no login, logout hidden when the login is off; `types.ts`, real client and mock
- [x] Docs: `docs/ux-flows.md`, README

**Done when:** (met 2026-11-28: `make test`, `make lint` and `make build` green, go.mod unchanged; checked in the browser on a fresh data dir: setup without login, user and password saved, setup then closed (409), login, logout, the wrong-password text, 429 after 10 failures even with the right password, API key login, a SABnzbd probe that leaves no key, a password change keeping this browser and ending another session, the login surviving a daemon restart, no login after switching it off (warning shown, Log out hidden, a wrong `X-Api-Key` still 401, a cross-site write 403), login page at phone width; the API key login on an old data dir is covered by tests only; the log had no password, hash or `apikey`; one full review and one re-review, no blockers left) `make test`, `make lint` and `make build` are green, and `go list -deps ./cmd/downstream` shows no new module. Table-driven tests pin every auth rule, the setup closing, the limiter, and that `X-Api-Key` and the SABnzbd API behave as before. Checked in the browser on a running daemon at desktop and phone width: setup on a fresh data dir, login and logout with the password, the wrong-password text and 429, login with the API key, no login after switching it off, a password change ending a second browser's session, and the API key login with a hint on an old data dir. The daemon log has no password and no `apikey`. One whole-branch review plus one re-review.

## M9: Release 0.0.1 (`feat/m9-release`)
Asked for by the owner on 2026-11-28: ship version 0.0.1 as a container image.

Decisions (2026-11-28):
- The image is published to **GHCR** (`ghcr.io/bhuaysan/downstream`) by a GitHub Actions workflow when a tag `v*` is pushed. No Docker Hub account.
- **Multi-arch:** `linux/amd64` and `linux/arm64`. The Dockerfile cross-compiles, so a local `buildx` build only emulates the runtime stage. The release workflow builds each platform on a native runner (`ubuntu-24.04-arm` for arm64) and joins them into one index, because apt under QEMU on the hosted runners failed ("getline: Cannot allocate memory", first release run).
- Each tag gets a **GitHub release** with its `CHANGELOG.md` section as notes. Tags with a suffix (`-rc1`) are pre-releases and do not move `latest`.
- Not in this release: standalone binaries and CI for pull requests (Later).
- The owner pushes `main` and the tag and sets the GHCR package to public once (`docs/releasing.md`).

Tasks:
- [x] `Dockerfile`: `--platform=$BUILDPLATFORM` for the web and Go stages, `GOOS`/`GOARCH` from `TARGETOS`/`TARGETARCH`, OCI labels (`source` links the package to the repo)
- [x] `.github/workflows/release.yml`: test, multi-arch build and push, GitHub release; actions pinned to commit SHAs
- [x] `CHANGELOG.md` with 0.0.1, `docs/releasing.md`
- [x] `docker-compose.example.yml` and README use the published image; `make docker` stays for local builds
- [x] Verified (2026-11-28): `make test`, `make lint`, `make docker` + `make e2e`; the arm64 image under QEMU prints `downstream v0.0.1` and has `par2` 0.8.1, `unrar` 7.12 and `7z` 25.01 (Debian's `7zip` installs `7z`, not `7zz`)
- [x] Whole-branch review plus one re-review (2026-11-28: no blockers; labels, timeouts, node pin and doc fixes done; action SHAs checked with `git ls-remote`)

**Done when:** (met 2026-11-28: the third release run was green, `test` in Debian trixie, native amd64 and arm64 builds, manifest and release; the package was public without a manual step, an anonymous registry request for `0.0.1` got 200, and `docker run ghcr.io/bhuaysan/downstream:0.0.1 --version` printed `downstream v0.0.1`; the first two runs failed before anything was pushed, see the fixes above and Later) the items above are ticked and the branch is merged. After the owner pushes `v0.0.1`, the workflow is green, `docker pull ghcr.io/bhuaysan/downstream:0.0.1` works on amd64 and arm64 without a login, and the GitHub release shows the 0.0.1 notes.

## M10: Production hardening and release 0.0.2 (`feat/m10-hardening`)
Asked for by the owner on 2026-11-29: close the gaps between "works" and "safe to run every day", then ship 0.0.2. Taken from the Later list.

Decisions (2026-11-29):
- **Login cannot be locked out by slow clients.** `POST /api/session` takes its limiter slot only after the body is decoded, and the request body has a read deadline. The server gets a `ReadTimeout` as a backstop that still allows large NZB uploads; there is no `WriteTimeout`, because SSE streams stay open.
- **CI** runs on every push and pull request: `make test` and `make lint` in the same `golang:*-trixie` container with `par2`, `unrar` and `7z` as the release test job, plus `make build`. The release workflow reuses that job instead of keeping its own copy.
- **Init process:** the image installs Debian's `tini` and starts the daemon through it (`ENTRYPOINT ["tini", "--", ...]`), so orphaned tool processes are reaped with `docker run`, Compose and Kubernetes alike. No Go module.
- **Time zone:** the image ships `tzdata`; `TZ` (for example `Europe/Berlin`) sets the zone for logs. The Compose example shows it, commented out. Without `TZ` it stays UTC.
- **Shutdown:** on SIGINT/SIGTERM short requests may finish; request contexts are cancelled after a grace period (about 8 s), so the indexer test and the NZB URL fetch end before the 10 s shutdown timeout and the daemon exits with 0. The engine's final checkpoint is unaffected.
- **Behind a reverse proxy:** a new startup setting `trusted_proxies` in `config.yaml` (`DOWNSTREAM_TRUSTED_PROXIES`, comma-separated IPs or CIDRs, empty by default). Only for a request whose peer address is in that list, `X-Forwarded-Proto: https` marks the session cookie `Secure`. Nothing else is read from forwarded headers. `config.example.yaml`, README "Behind a reverse proxy" and `docs/api.md` describe it.
- **Engine pause reason survives a restart:** migration `0004` adds the reason to the job row; the engine saves it when it pauses a job on its own and clears it on resume. A job the engine paused before the restart still shows its reason afterwards.
- **Release 0.0.2** at the end: `CHANGELOG.md` section, the owner pushes `main` and the tag `v0.0.2` as for 0.0.1.
- **Real-world check by the owner** with real news server and indexer accounts runs alongside (several days, large releases, failover to a block account, restarts mid-download). Blockers it finds go into this milestone; everything else into Later.

Tasks:
- [x] Contracts (main): `config` field and env var, migration `0004`, store method stubs, `docs/api.md` (cookie `Secure` rule), `docs/ui-integration.md` if the browser auth notes change
- [x] API: limiter slot after decoding, body read deadline on `POST /api/session` (and the unauthenticated setup endpoints), server `ReadTimeout`; drop `loginLimiter.full()`/`fail()` and move their tests to `begin`/`end`; regression test with a slow body that must not block a normal login
- [x] API: `trusted_proxies` and `X-Forwarded-Proto` for the cookie's `Secure` flag; table-driven tests (trusted peer with https, trusted peer with http, untrusted peer with https, IPv6, CIDR)
- [x] Daemon: shutdown grace period that cancels request contexts before the shutdown timeout; test that a hanging indexer test ends and `run` returns nil
- [x] Engine and store: save, load and clear the engine pause reason; test that an engine-paused job keeps its reason across a restart
- [x] CI: `.github/workflows/ci.yml` on push and pull request (test, lint, build), reused by `release.yml`; actions pinned to commit SHAs
- [x] Image: `tini` and `tzdata` in the runtime stage, `ENTRYPOINT` through `tini`, `TZ` in `docker-compose.example.yml`; `make e2e` checks that `tini` is PID 1 and reaps an orphaned child
- [x] Docs: README (reverse proxy, time zone), `config.example.yaml`, `CHANGELOG.md` 0.0.2
- [x] Whole-branch review plus one re-review (2026-11-29: no blockers; fixed the login body drain under the deadline, force-close after the shutdown timeout, IPv4-mapped proxy entries and doc nits; re-review ready to merge, its two non-blockers are under Later)

**Done when:** (2026-11-29, merged: `make test`, `make lint`, `make build`, `make docker` and `make e2e` green, no new module and no cgo package; on a running daemon ten stalled login bodies got 408 after 5 s while a normal login answered 204, the cookie was `Secure` only from the trusted peer with `X-Forwarded-Proto: https`, `docker stop` during a hanging indexer test exited 0 in 0.15 s, `TZ=Europe/Berlin` gave `+01:00` log times, and no log held a key or `apikey`. The engine pause reason across a restart is covered by `internal/engine/pause_reason_m10_test.go`; the live check was not run because deleting the job folder was blocked in auto mode. The release run for `v0.0.2` was green, its CI jobs (test, lint, build) included, as was the first CI run on `main`; the GitHub release shows the 0.0.2 notes and `docker run ghcr.io/bhuaysan/downstream:0.0.2 --version` prints `downstream v0.0.2`. Still open: the owner's real-world check) the items above are ticked and the branch is merged. `make test`, `make lint`, `make build`, `make docker` and `make e2e` are green, and `go list -deps ./cmd/downstream` shows no new module. The CI workflow is green on the branch's first push. Checked on a running daemon: ten slow-body login requests do not stop a normal login; behind a proxy listed in `trusted_proxies` the cookie is `Secure`, from any other peer it is not; `docker stop` during a hanging indexer test exits with 0 within the grace period; an engine-paused job shows its reason after a restart; with `TZ=Europe/Berlin` the log times are local. The daemon log has no password and no `apikey`. After the owner pushes `v0.0.2`, the release workflow is green and `docker run ghcr.io/bhuaysan/downstream:0.0.2 --version` prints `downstream v0.0.2`.

## M11: Review fixes (`feat/m11-review-fixes`)
Entered on 2026-11-29 at the owner's request, from a review of the whole codebase on `main` at release 0.0.2. Eight reviewers each read one area completely. `make test` and `make lint` were green. The review found no data loss, no deadlock and no security hole in normal use. Most findings are at the edges: answers from real providers and indexers that the fakes do not produce, and races between a fetch and SSE in the UI.

This milestone holds the 7 high findings and 25 of the 28 medium ones. The low ones are under Later, marked "(2026-11-29 review)". Every high finding and part of the medium ones were checked against the code a second time. "(suspected)" means the code path is confirmed but the behaviour of the other side (provider, indexer, tool) is not.

Decisions (2026-11-29, with the owner):
- **Scope:** three larger par2 changes move to Later, because they are features and performance work, not bug fixes: smart par2 per set, trimming the extra files par2 scans, and recognising par2 files by their magic.
- **First-run setup:** `POST /api/setup/login` refuses mode `off`. The login can be switched off afterwards in Settings. While the login is off, the UI shows a permanent banner. A one-time setup code in the log was rejected: it costs a `docker logs` on every install.
- **Event stream per tab:** the stream closes while the tab is hidden and reopens, with the refetch of a reconnect, when the tab shows again. Sharing one stream across tabs was rejected as too much code for the gain. Unencrypted HTTP/2 is no option: browsers speak HTTP/2 over TLS only.
- **Stale queue fetches:** the daemon numbers queue snapshots and job events with one increasing sequence, and the client drops a fetched snapshot that is older than what SSE already delivered, as search does with `revision`. Client-only bookkeeping was rejected: it does not cover changed fields.
- **Release 0.0.3** at the end: `CHANGELOG.md` section, the owner pushes `main` and the tag `v0.0.3` as for 0.0.2.
- **Web fixes without automated tests** (orchestrator, 2026-11-30): `web/` has no test framework and no dependency may be added, so the web fixes, the high-priority `Menu` and `Button` ones included, were checked in the browser against the mock instead of with a regression test.
- **Checkpoint failures** reuse the existing `disk-full` warning instead of a new code (m11-engine, 2026-11-30).
- **Queue events** carry `seq`; above 32 changed jobs one `queue.changed` replaces their `job.updated` events (m11-queue-seq, 2026-11-30).

Tasks, contracts:
- [x] Contracts (main): `docs/api.md` (the sequence number on `QueueSnapshot` and on the job events, the 400 for mode `off` in `POST /api/setup/login`, the corrected note on logging URL paths, the 1 MiB cap for urlencoded SABnzbd forms), the types in `web/src/api/` and the mock, `docs/search-syntax.md` rule 6, and the `nntptest` option that refuses after `AUTHINFO PASS`

Tasks, high priority:
- [x] Engine and NNTP: a per-article reply other than 430, 500 or 501 (423, 451, 411, 503) counts as transient. The segment goes back to the front of the same server's queue without a tried mark, the backup server is never asked and the job never ends (`internal/engine/worker.go` `classifyFetch`, `internal/nntp/errors.go` `ResponseError.Is`, `internal/engine/sched.go` `requeue`). Treat 411, 423 and 451 as a miss and cap transient retries per segment and server. Two reviewers found this independently; which providers send these codes is not verified.
- [x] NNTP pool: a 481 or 482 on a new connection fails the whole pool with "rejected the login", even while other connections of the same account are open (`internal/nntp/pool.go` `dialDone`). With other connections open or being dialed, treat it like 400 and lower the limit. `nntptest` needs an option to refuse after `AUTHINFO PASS`; today it refuses only at the greeting. (suspected: which providers answer this way)
- [x] Search: an apostrophe splits a word (`grey's` becomes `grey s`), so the local filter drops `Greys.Anatomy…` and the search shows 0 results while the indexer reads "done" (`internal/search/query.go` `normalizeTokens`, `internal/search/filter.go`). Remove apostrophes (U+0027, U+2019) inside a word in the query, title and release tokenizers, and update rule 6 in `docs/search-syntax.md`.
- [x] API: an indexer key inside a URL path (`…/getnzb/abc.nzb&i=1&r=KEY`, no `?`) is logged and becomes the fallback job name, which shows in the UI, the history and the SABnzbd API (`internal/api/nzb.go` `addFromURL` and `urlName`, the copy in `internal/api/sabnzbd.go` `sabAddURL`). Log scheme and host only, and cut the name at the first `&` or `;`. `docs/api.md` says the path is safe to log; correct it.
- [x] Web: `Menu` focuses its first item again on every re-render, because its effect depends on an inline `onOpenChange`. While a search is running, Enter can then grab into the wrong category or unpaused (`web/src/components/ui/Menu.tsx`, `web/src/pages/search/ResultsTable.tsx`). Run the focus step only when `open` turns true.
- [x] Web: `Button` sets `disabled={disabled ?? loading}`, so a caller that passes `disabled={false}` keeps a loading button clickable. A double click on "Save and continue" in the setup creates the server or indexer twice; neither table has a unique constraint (`web/src/components/ui/Button.tsx`, `web/src/pages/onboarding/ServerStep.tsx`, `IndexerStep.tsx`). Use `disabled || loading`.
- [x] Engine: a whole-file `crc32` mismatch is only logged. Without par2 the job ends `completed` and not damaged (`internal/engine/finish.go` `fileDone`). Count a checked mismatch as damage on the file. Rare, but it reports a file known to be corrupt as a success.

Tasks, medium priority, engine and protocol:
- [x] A checkpoint that keeps failing (data dir full or read-only) is only logged; downloads go on without resume state and no warning shows (`internal/engine/resume.go`). After a few failures in a row, show a status warning and pause the queue as `diskProblem` does.
- [x] A job folder name the file system refuses (vfat, exFAT, CIFS, a name over the limit) pauses the whole queue instead of failing the job, and does so again after every resume (`internal/engine/worker.go` `handle`). Send a folder-create error that matches `nameError` to `failJob`.
- [x] `MoveJob` and `CategoriesChanged` publish one `job.updated` per changed job. With 300 or more jobs that overruns the 256-event buffer and drops every SSE client (`internal/engine/commands.go`, `internal/engine/post.go`, `internal/engine/events.go`). Publish one queue-level event above a threshold.
- [x] An NZB that declares `iso-8859-1`, `windows-1252` or `us-ascii` is rejected as invalid (`internal/nzb/parse.go`). Set a `CharsetReader` from the standard library.
- [x] A subject without quotes gives a file name such as `x.part01.rar yEnc (1_52)`, which `Classify` does not recognise: no par2 hold-back, no verify, no extraction. The yEnc `name=` is never used (`internal/nzb/name.go`). Strip the `yEnc (n/m)` counter in the fallback.

Tasks, medium priority, post-processing:
- [x] One broken nested archive fails the whole job and removes everything already extracted; "Retry extract" hits the same archive again (`internal/postproc/process.go`). Leave a failing nested set as a file, write a warning and go on.
- [x] A volume group without a recognised first volume is skipped without a warning, so the job ends `completed` with raw volumes (`internal/postproc/archive.go`). Write a warning for each such group.
- [x] Old-style volumes after `.r99` (`.s00`, `.t00`) are not part of the set, so cleanup leaves them and they are moved as content (`internal/postproc/archive.go` `reOldRar`).
- [x] `Discover` records the tool version but never compares it, and link safety during a tool run depends on the tool build (unrar before 6.12, p7zip 16.02). Warn below a minimum version. The image is not affected. (suspected)

Tasks, medium priority, search and indexers:
- [x] HTTP 429 with a Newznab `<error>` body is not treated as a rate limit, so no backoff starts (`internal/indexer/http.go` `answerError`, `internal/indexer/errors.go`). Keep the HTTP status on the parsed error and map code 429. (suspected: Prowlarr answers this way)
- [x] A running backoff is checked before the response cache, so cached results vanish on a re-sort or a facet click (`internal/search/service.go` `resolveLocked`). Check the cache first.
- [x] The backoff is keyed by indexer id only and survives a key or URL change and a passing indexer test (`internal/search/service_fetch.go`, `service_grab.go`). Clear it when `RefreshCaps` succeeds.
- [x] One stray HTML entity or bare `&` in the XML fails the whole indexer answer (`internal/indexer/parse.go`). Set `Strict = false` and `Entity = xml.HTMLEntity` for caps and search bodies. (suspected: how often indexers send this)

Tasks, medium priority, API and security:
- [x] An open `/api/events` stream survives logout, a password change and cookie expiry, although `docs/api.md` says a login change ends every session (`internal/api/events.go`). Check the session again on every ping.
- [x] The SABnzbd multipart reader stores text fields before the key is checked: up to 100 MiB of memory per unauthenticated request (`internal/api/sabnzbd.go` `sabReadMultipart`). Keep only the `apikey` field until the request is authenticated.
- [x] Anyone who reaches a fresh instance before the owner can finish the first-run setup, mode `off` included (`internal/api/login.go` `setupLogin`). Refuse mode `off` in the setup with a 400, take the choice out of the setup step (`web/src/pages/onboarding/LoginStep.tsx`) and the mock, and show a permanent banner while the login is off. The banner uses an existing `DESIGN.md` component; a new one goes through `DESIGN.md` first.
- [x] No response sets `Content-Security-Policy`, `frame-ancestors`, `X-Content-Type-Options` or `Referrer-Policy`; with the login off the UI can be framed (`internal/webui/webui.go`, `internal/api/api.go`). Add one middleware in `NewRouter`.
- [x] Each tab holds one event stream over HTTP/1.1, so from the sixth tab on every request waits for a free connection (`web/src/api/sse.ts`). Close the stream while `document.hidden` and reopen it, with the reconnect refetch, when the tab is visible again. Six visible windows still hit the limit; say so in the README.

Tasks, medium priority, web UI:
- [x] A queue GET that answers late overwrites newer SSE data: a finished job comes back and a new job vanishes. Search guards against this with `revision`, the queue does not (`web/src/api/queries.ts` `useQueue`). The engine numbers queue snapshots and job events with one increasing sequence; the client keeps the highest number it has seen and drops an older fetched snapshot. Also drop the extra queue invalidation after a PATCH.
- [x] `fetchNextPage` in History cancels a refetch in flight, so the newest entry is missing after a job finishes (`web/src/pages/HistoryPage.tsx`). Check `isFetching`, or pass `cancelRefetch: false`.
- [x] History refetches every loaded page on each finished job and each window focus (`web/src/api/queries.ts`, `web/src/api/cache.ts`). Set `staleTime: Infinity` and refetch only the first page on `history.added`.
- [x] The age facet treats `age:<30d` and `age:>30d` as the same value, because `opnorm` strips `<` and `>` (`web/src/pages/search/queryText.ts` `canonical`). Compare the raw operator text for `age` and `size`.
- [x] Retrying a failed indexer brings back the old pin, so results already shown disappear (`web/src/pages/search/useStableResults.ts`). Pin again when a snapshot of the same search goes from done to running.
- [x] Server reorders are computed from the list as rendered, so two quick moves leave two servers with one priority (`web/src/pages/settings/useServerActions.ts`). Block moves while one is pending.
- [x] "Test" with an empty name fails with "name must not be empty", although the setup step asks the user to test first (`web/src/pages/onboarding/IndexerStep.tsx`, `ServerStep.tsx`, `web/src/pages/settings/ServerEditor.tsx`, `IndexerEditor.tsx`). Check the name before the test, or let the test endpoints skip it.

Tasks, closing:
- [x] Docs: `CHANGELOG.md` 0.0.3, README (the six-connection limit, login-off banner)
- [x] Whole-branch review plus one re-review (2026-11-30: no blockers; fixed before merge the stale queue cache after a reconnect or `queue.changed`, the retry cap per segment and server, SABnzbd fields before the key (kept up to 64 KiB), a wall-clock test and split-zip parts taken for rar volumes; re-review ready to merge, its non-blockers are under Later)

**Done when:** (2026-11-30, merged: `make test` with `-race`, `make lint`, `make build`, `make docker` and `make e2e` green; `go.mod` and `web/package.json` unchanged; every high-priority Go fix has a regression test that fails without it, the pool fix with the new `nntptest` option `RefuseLoginFrom`; the web fixes were checked in the browser against the mock, see Decisions; `docs/api.md`, `docs/search-syntax.md`, the mock and the real client agree. The release run for `v0.0.3` follows the push) the tasks are ticked and the branch is merged. `make test`, `make lint`, `make build`, `make docker` and `make e2e` are green, and `go list -deps ./cmd/downstream` shows no new module. Every high-priority fix has a regression test that fails without it; for the pool fix that test uses the new `nntptest` option. `docs/api.md`, `docs/search-syntax.md`, the mock and the real client agree with the changed behaviour. After the owner pushes `v0.0.3`, the release workflow is green and `docker run ghcr.io/bhuaysan/downstream:0.0.3 --version` prints `downstream v0.0.3`.

## M12: Block accounts (`feat/m12-block-accounts`)
Entered on 2026-11-30 at the owner's request. Block accounts (prepaid volume, for example 500 GB) serve as backup servers. Downstream already uses them as a fallback: servers are tried by `priority`, and on 430 the next tier is asked (`internal/engine/doc.go` "Failover"). What is missing: nobody can see how much of a block is used, and Downstream keeps using an empty block until the provider refuses it. Per-job usage exists (`job_servers`: articles and raw body bytes per job and server, booked in `internal/engine/finish.go` `accountLocked`), but it is deleted with the job and summed nowhere.

**Goal:** see how much each news server has downloaded, and stop using a block account before it runs dry. Starts after M11 is merged.

Decisions (2026-11-30, with the owner):
- **Scope:** a usage counter and a quota. No expiry date and no retention per server.
- **Counter:** Downstream counts the raw article bytes it receives per server (what `job_servers.bytes` already counts) in a new table `server_usage (server_id, day, articles, bytes)`, one row per server and local day (the daemon's `TZ`). It is written in the same transaction as the resume checkpoint (`store.SaveProgress`), so a crash never counts a segment twice. It survives deleting jobs and history; deleting a server deletes its rows. Usage from before the upgrade is not backfilled. The count is a little below the provider's, because 430 replies and unusable bodies are not counted, and the UI says so.
- **Quota:** a server can have a block size (`quotaBytes`, 0 = no block) and a used amount (`quotaUsedBytes`). The used amount counts up with each checkpoint (`UPDATE servers SET quota_used_bytes = quota_used_bytes + ?`), and the owner can correct it from the provider's account page. The UI uses decimal GB and TB, as providers do.
- **Low and used up:** warning `server-quota-low` when less than 10 % of the block is left (fixed, no setting). When the used amount (stored plus not yet saved) reaches the block size, the runner stops its workers and the server gets status `quota-used-up` and warning `server-quota-used-up`, as a rejected login does today. The jobs go on with the other servers. The server is no longer a candidate, so segments left without a candidate become missing, as with a disabled server. Workers already fetching can overshoot by what is in flight (connections × pipeline depth articles). A server whose used amount is already at the limit is not started.
- **Back in use:** ReloadServers starts the server again when its block size or used amount changes so that something is left. A passed connection test alone does not start it.
- **Provider refuses:** no guessing from reply texts. When a server with a block rejects the login, the existing message adds "If the block is used up, top it up and update the amount in Settings."
- **Release 0.0.4** at the end, as for 0.0.3.

Tasks:
- [x] Contracts (main): `docs/api.md` (`Server.quotaBytes`, `quotaUsedBytes`, `usage {todayBytes, monthBytes, totalBytes}`; `ServerInput.quotaBytes` and `quotaUsedBytes`, omitted means keep; status `quota-used-up`; warnings `server-quota-low` and `server-quota-used-up`; the error texts), the types in `web/src/api/`, the mock, migration `internal/store/migrations/0005_server_usage.sql`
- [x] Store (tests first): the quota columns in `Server` and `ServerInput`, the `server_usage` rows and the quota counter in `SaveProgress`, a query for today, this month and the total per server, removing the rows with the server
- [x] Engine (tests first, e2e with `nntptest`): booking against the quota in `accountLocked`; the runner stops at the limit and saves `quota-used-up` (the `doc.go` "Failover" rule: a server's state changes only in its runner or in ReloadServers); the low warning; no start at the limit; restart after a changed quota; the login hint. Update `doc.go`.
- [x] API: validation (block size and used amount ≥ 0), usage in `GET /api/servers`, the new status and warnings
- [x] Web: the server editor gets a "Block account" part (block size, already used, what is left as a `ProgressBar`); the server list shows what is left and this month's usage; the run bar shows the two warnings. Only components from `DESIGN.md`.
- [x] Docs: `CHANGELOG.md` 0.0.4, README (block accounts as backup servers: priority plus quota)
- [x] Whole-branch review plus one re-review (2026-11-30: no blockers; fixed before merge a top-up race that could leave a server stopped, the status after a top-up, usage of jobs that left the queue, the login hint after removing a block and doc wording; the web task already sends `quotaUsedBytes` only when changed; re-review ready to merge, its non-blockers are under Later)

**Done when:** (2026-11-30, merged: `make test`, `make lint`, `make build`, `make docker` and `make e2e` green, no dependency file changed; `TestE2EQuotaBackupStopsAtLimitAndComesBack` proves the backup scenario and `TestE2EQuotaUsageSurvivesRestartAndHistoryDelete` the usage; the web part was checked against the mock at desktop and phone width in both themes, not yet on a running daemon with fake servers; the release run for `v0.0.4` follows the owner's push) the tasks are ticked and the branch is merged. `make test`, `make lint`, `make build`, `make docker` and `make e2e` are green, and `go list -deps ./cmd/downstream` shows no new module. An engine e2e test with two `nntptest` servers shows: the backup with a small block delivers the primary's 430 articles, stops at its block size with `quota-used-up`, the job goes on with the missing articles counted, and after a raised block size the backup is used again. Usage survives a restart and a history delete. Checked on a running daemon with fake servers: the low and used-up warnings in the run bar, what is left in Settings, correcting the used amount. `docs/api.md`, the mock and the real client agree. After the owner pushes `v0.0.4`, the release workflow is green and `docker run ghcr.io/bhuaysan/downstream:0.0.4 --version` prints `downstream v0.0.4`.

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
