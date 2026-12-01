# Roadmap history

The finished milestones M0 to M12 and the design tracks D1 and D2, with their tasks, decisions and "Done when" criteria, as they stood when each one was merged. Code comments and docs that cite "ROADMAP M<N>" or "ROADMAP D<N>" refer to the sections here. Open work is in [ROADMAP.md](../ROADMAP.md); user-facing changes per release are in [CHANGELOG.md](../CHANGELOG.md).

Each milestone was built on its own branch, `feat/m<N>-<slug>` (design track `feat/d<N>-<slug>`), and merged into `main` once every box under "Done when" was ticked.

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
- [x] Totals and charts survive deleting history entries and deleting a server; "Reset statistics" clears them (store tests)
- [x] Migration 0006 backfills `job_stats` from an existing database (migration test)
- [x] A segment missing on the primary and found on the backup counts one `missing` for the primary (engine test with `nntptest`)
- [x] Indexer searches, errors and grabs are counted (search test with `httptest`)
- [x] The Statistics page works against the mock (populated and empty) and against a real daemon, checked in the browser
- [x] `make test` and `make lint` pass; `go list -deps ./cmd/downstream` has no cgo
- [x] `code-reviewer` verdict is "ready to merge"
