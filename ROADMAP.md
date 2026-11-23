# Roadmap

Each milestone is built on its own branch, `feat/m<N>-<slug>`, and merged into `main` once every box under "Done when" is ticked. Tick tasks off (`[x]`) as you finish them, in the same commit as the work.

**Status:** M0 is done on `feat/m0-scaffold`: the daemon starts, serves the UI shell from the binary and answers `/api/health`. M1 is next.

Open **(verify)** items in `docs/specs/` must be checked during the milestone that uses them (M1: NZB link; M3: par2 exit codes, par2 output text, 7z password flag; M4: Newznab error codes and subcategories).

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

## M1: Protocol layer (`feat/m1-protocol`)
- [ ] `nzb`:
  - [ ] Parse files, segments (number, bytes, message-id), groups and meta (password, title)
  - [ ] Classify files: par2 index, par2 volume, rar volume, other
- [ ] `yenc`:
  - [ ] Decode `=ybegin` / `=ypart` / `=yend`, with escaping and dot-stuffing
  - [ ] Check CRC32 per part and for the whole file
  - [ ] Return part begin/end offsets
- [ ] `nntp` client:
  - [ ] TLS and plain connections, `AUTHINFO USER/PASS`
  - [ ] `BODY <id>`, `STAT`, `GROUP`, `DATE`
  - [ ] Map response codes to errors: `ErrNoSuchArticle` (430), auth failure, too many connections
- [ ] `nntp` pipelining: several `BODY` commands in flight per connection, with a configurable depth
- [ ] `nntp` pool:
  - [ ] One pool per server, connection limit, idle timeout, reconnect with backoff
  - [ ] Test-connection helper for the UI
- [ ] `nntptest`:
  - [ ] In-process fake server with configurable articles, auth, 430s, delays and dropped connections
  - [ ] Helper that turns a file into yEnc articles plus a matching NZB

**Done when:**
- The decoder tests pass against reference vectors, including CRC mismatches.
- The client works against `nntptest` with auth, pipelining, 430 handling and reconnects.
- `go test -race ./internal/...` is green.

---

## M2: Download engine (`feat/m2-engine`)
- [ ] `store`: embedded migrations and the tables:
  - `servers`, `indexers`, `categories`, `settings`
  - `jobs`, `job_files`, `segments_done` (bitmap), `history`, `job_log`
- [ ] Repositories with tests (use a temporary SQLite file)
- [ ] Queue: add, remove, reorder, priority, and pause/resume per job and globally
- [ ] Scheduler:
  - [ ] Hand segments to per-server workers
  - [ ] Try servers in priority order, falling through on 430
  - [ ] Mark a segment failed only after every server misses
- [ ] File assembly: pre-allocate, then `WriteAt` at the yEnc part offset, then fsync and close
- [ ] Resume: save the bitmap and skip finished segments after a restart
- [ ] Speed limit (token bucket) that can be changed at runtime
- [ ] Smart par2: hold back recovery volumes and release them on demand
- [ ] API:
  - [ ] `POST /api/nzb` (upload or URL)
  - [ ] `GET/PATCH/DELETE /api/queue...`
  - [ ] `/api/servers` CRUD plus `POST /api/servers/{id}/test`
- [ ] SSE `/api/events`: job progress, speed, state changes
- [ ] Watch folder for `.nzb` files

**Done when:** the end-to-end test downloads a file through `nntptest` and its SHA-256 matches the original. It must also pass these variants:
- Failover to a backup server
- Killing and restarting the engine part-way through
- The speed limit being respected, within a tolerance

---

## M3: Post-processing (`feat/m3-postproc`)
- [ ] Tool discovery: `par2`, `unrar`, `7z`, with configurable paths and a status endpoint
- [ ] Verify with `par2 v`. Run `par2 r` only when needed, and ask the engine for more recovery blocks if there are not enough.
- [ ] Extract with `unrar x` or `7z x`: multi-volume and nested archives
- [ ] Clean up archives and par2 files, then move the result to the category folder. If a name is already taken, add a suffix.
- [ ] Save each stage's output to `job_log`, and make history entries
- [ ] `GET /api/history`, `POST /api/history/{id}/retry`
- [ ] `/api/categories` CRUD (name, output folder, default priority)

**Done when:** end-to-end tests cover these cases:
- A clean download
- A corrupted download that par2 repairs
- Extraction of a 7z archive and of a rar archive

Tests whose tool is not installed are skipped. A failed repair leaves the job `failed` with a readable log.

---

## M4: Indexers and search (`feat/m4-search`)
- [ ] `indexer`: Newznab client
  - [ ] Read `caps` (search types, categories) and cache it
  - [ ] `search` / `tvsearch` / `movie` / NZB download
  - [ ] Timeouts per indexer, redact the API key in logs
- [ ] `/api/indexers` CRUD plus `POST /api/indexers/{id}/test`, which returns the caps
- [ ] Query parser (spec in `docs/search-syntax.md`):
  - [ ] Free text, `"phrase"`, `-exclude`
  - [ ] `size:`, `age:`, `cat:`, `res:`, `codec:`, `group:`, `indexer:`
  - [ ] `sXXeYY`, `season:`, `ep:`, `imdb:`, `year:`
- [ ] Release-name parser: resolution, source, codec, HDR, audio, group, season and episode, year
- [ ] Fan-out:
  - [ ] Search all indexers at the same time, map the query to Newznab parameters by each indexer's caps, filter the rest locally
  - [ ] Report errors per indexer
- [ ] Dedupe: normalized title plus size within ~1%, merged into one result that keeps every source
- [ ] Ranking (relevance from term match, completeness, grabs and age), sorting options, facets
- [ ] Result cache with a TTL, search history, saved searches, "already downloaded" badge
- [ ] `GET /api/search`, `POST /api/search/grab` (fetch the NZB, then queue it)

**Done when:**
- The parser tests are table-driven and cover every operator.
- Fan-out tests against fake `httptest` indexers include a slow one and a failing one.
- Dedupe and ranking have tests.
- A grab from a fake indexer ends up in the queue.

---

## M5: Web UI (`feat/m5-ui`)
- [ ] API client in `web/src/api/`, typed to match the Go DTOs. SSE updates the query cache.
- [ ] Browser auth: decide how the UI gets the API key (it is generated into `<data-dir>/api_key`; every `/api` route except `/api/health` needs it). EventSource cannot set headers, so SSE needs a cookie or another scheme that never puts the key in a logged URL.
- [ ] Queue page: progress, speed, ETA, drag to reorder, pause/resume, delete, NZB upload (drag & drop) and add by URL
- [ ] History page: status, size, duration, stage log drawer, retry
- [ ] Search page: query bar with syntax hints and autocomplete, facet sidebar, sortable results table, grab button with a category picker, saved searches
- [ ] Settings:
  - [ ] Servers, with a "Test" button
  - [ ] Indexers, with a "Test" button that shows the caps
  - [ ] Categories, paths, speed limit and tool paths
- [ ] Global status bar: total speed, remaining size, pause-all button

**Done when:** `pnpm -C web build` and the type-check pass. Every page works against a running daemon and has been checked in the browser.

---

## M6: Packaging and docs (`feat/m6-packaging`)
- [ ] Multi-stage `Dockerfile` whose runtime image includes `par2`, `unrar` and `7z`
- [ ] `docker-compose.example.yml`
- [ ] `docs/search-syntax.md`, `docs/architecture.md`, README with setup steps
- [ ] Release build: version flag via ldflags

**Done when:** `docker build` succeeds. The container starts, serves the UI and can complete a download against a configured server.

---

## Later (not scheduled)
- RSS watchlists that grab automatically
- A SABnzbd-compatible API for Sonarr and Radarr
- Notifications (ntfy, Discord, email)
- Renaming obfuscated files using par2 hashes
- Unpacking while the download is still running
- Archive password lists
