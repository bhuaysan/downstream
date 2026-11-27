# Architecture

Downstream is one Go process with an embedded React UI. This note gives the overview: which package does what, what happens to a job from NZB to finished folder, how search fans out, and where state lives. The details are in the package docs (`doc.go`) and in [postproc.md](postproc.md), [search.md](search.md) and [api.md](api.md); this file links to them instead of repeating them.

## Packages

```
cmd/downstream          flags, config, wiring, graceful shutdown
  │
  ├─ internal/api       REST handlers, SSE (/api/events), auth
  │    ├─ internal/engine     queue, scheduler, segment workers, resume, speed limit
  │    │    ├─ internal/postproc  par2 verify/repair, unrar/7z extract, cleanup, move
  │    │    ├─ internal/nntp      NNTP client and per-server connection pools
  │    │    ├─ internal/yenc      yEnc decoder with CRC32 check
  │    │    └─ internal/nzb       NZB parsing, file classification, name sanitizing
  │    └─ internal/search     query parser, release-name parser, fan-out, dedupe, ranking, facets
  │         └─ internal/indexer   Newznab client (caps, search, NZB fetch)
  ├─ internal/webui     serves the embedded web/dist with SPA fallback
  └─ internal/config    config.yaml and DOWNSTREAM_* variables

internal/store          SQLite (pure Go), migrations, repositories; used by api, engine, postproc, search
```

Dependencies point one way: `api` → `engine` / `search` → the protocol packages (`nntp`, `nzb`, `yenc`, `indexer`) and `store`. A lower package never imports `api` or `engine`. Where a lower package needs something from a higher one, it defines a small interface and the higher one implements it. For example `postproc` defines `Reporter`, and the engine passes one in so post-processing can report stage changes without importing the engine.

`main.go` builds everything with constructors (`store.Open`, `postproc.New`, `engine.New`, `search.New`, `api.NewRouter`) and runs three things in one `errgroup`: `engine.Run`, `search.Service.Run` and the HTTP server. SIGINT or SIGTERM cancels the context. The engine then saves a final resume checkpoint, open SSE streams end, the HTTP server gets 10 seconds to finish open requests, and the database is closed last.

## Life of a job

```
NZB in ─▶ queued ─▶ downloading ─▶ verifying ─┬─────────────▶ extracting ─▶ cleaning ─▶ completed
 (upload,      ▲                               ├─▶ repairing ─┘
  URL, grab,   └──── need more recovery blocks ┘
  watch folder)
                 any stage ─▶ failed        queued, downloading, verifying, repairing, extracting ⇄ paused
```

### 1. NZB in

An NZB reaches the engine (`Engine.AddNZB`) in one of four ways: an upload or a URL through `POST /api/nzb`, a grab from search results, or a file in the watch folder. `nzb.Parse` caps the size, never resolves external entities and sanitizes every file name. Each file is classified: content, par2 index or par2 recovery volume. The job and its files are saved to SQLite before anything is downloaded, and the job joins the queue as `queued`.

### 2. Download

The engine runs one runner per enabled server. Each runner owns an `nntp.Pool` with the configured number of connections, and keeps four BODY commands in flight per connection (`nntp.DefaultPipelineDepth`). The scheduler hands segments to the workers in queue order.

**Server priority and failover.** Servers are grouped into tiers by `priority`, lowest number first; servers with the same number share the load. A segment starts in the best tier that has a usable server. When a server answers 430 (no such article), or sends a body that is not usable yEnc, the segment moves to the next server in the same tier, then to the next tier. A segment is marked missing only after every server has missed it. That is how a backup block account fills the gaps of the main one. A server that rejects the login is taken out until its settings change or a connection test passes; one that is unreachable is retried after a backoff. The full rules are in `internal/engine/doc.go`, "Failover".

**Writing.** Each article is decoded by `yenc` straight into a buffer, checked against its CRC32 and written with `WriteAt` at its `=ypart begin` offset into the target file. The target file is created at its full size first. There are no temporary files per segment. An article whose CRC does not match is kept and counted as damaged; par2 repairs it later.

**Speed limit.** A token bucket shared by all workers. It is set in **Settings → Downloads** and changes without a restart.

### 3. Resume

Finished and missing segments are kept as one bitmap each per file. A checkpoint first fsyncs every file with new data, then saves the bitmaps in one SQLite transaction, so a saved bit never points at data that is not on disk. Checkpoints run every 2 seconds, when a file completes, when a job is paused, and on shutdown. After a graceful stop nothing is downloaded again; after a crash, at most the last 2 seconds.

At startup the engine checks the files of every job that has not reached post-processing against the disk. A file that is gone or has the wrong size loses its bits and is fetched again. A job whose stored NZB cannot be read fails with the reason instead of blocking the start.

### 4. Smart par2

Recovery volumes are held back on the first pass. When the download is done, post-processing runs `par2 v`. If par2 says it needs N more recovery blocks, the engine releases just enough held-back volumes for N blocks, the job goes back to `downloading`, and verify runs again when they are in. A download without damage never fetches a recovery volume.

### 5. Post-processing

One post-processing goroutine, owned by `engine.Run`, takes finished downloads in queue order, one job at a time, while other jobs keep downloading. `postproc` runs the stages:

- **verifying**: `par2 v` for every par2 set in the job.
- **repairing**: `par2 r` when verify found damage it can repair.
- **extracting**: `unrar x` or `7z x` per archive set into the job's `_unpack` folder, then nested archives. After each pass, links and special files are removed and size and entry caps are enforced.
- **cleaning**: deletes par2 files and archives (when **Clean up after success** is on), then moves the result to `<completed folder>/<category folder>/<job name>`. Across file systems, for example between Docker volumes, it copies into a staging folder, fsyncs and renames, so a crash never leaves a half-copied file under its real name.

Every tool runs with `exec.CommandContext` and an argument list, never through a shell. Pausing or deleting a job kills the running tool. A missing tool disables only the stage that needs it. The engine saves and publishes every stage change; `postproc` never writes job state itself.

Details, including how files no par2 set protects are handled and what retry does: [postproc.md](postproc.md).

### 6. History

When a job ends, the engine saves it to the history as `completed` (with its output folder) or `failed` (with the stage, a plain reason and the tool output). It then leaves the queue. A failed job keeps its files in the incomplete folder, so **Retry** in the history can start it again at download, repair or extract, and fetches only what is missing.

## Job states

`queued → downloading → verifying → repairing → extracting → cleaning → completed | failed`, plus `paused`.

- Every state change is saved to the store first and then published on SSE (`job.updated`).
- `repairing` only appears when a repair runs; `verifying` and `extracting` always do, so every job shows the same stage list.
- A job in `cleaning` cannot be paused: cleaning deletes par2 files, so it cannot restart at verify.
- The global pause stops downloads, not post-processing.
- After a restart, a job saved in `verifying`, `repairing` or `extracting` starts again at `verifying`; a job saved in `cleaning` finishes cleaning.

## Search

`search.Service.Search` parses the query ([search-syntax.md](search-syntax.md)) and asks every enabled indexer at once, each in its own goroutine owned by the service:

1. `Plan` turns as much of the query as the indexer's caps allow into Newznab parameters (`t=search|tvsearch|movie`, `q`, `cat`, `season`, `ep`, `imdbid`, `maxage`). Caps are cached for 24 hours.
2. Each indexer gets 15 seconds. Responses are cached for 15 minutes.
3. Everything the indexer could not do (size, resolution, group, excluded words, ...) is filtered locally. Results from several indexers for the same release are merged, ranked, and summed up into facets.

**Partial failure.** An indexer that fails, times out or is rate-limited is reported with its own state and a plain message. The others' results are shown anyway. The UI can retry a single indexer.

Each answer from an indexer produces a new snapshot of the run, which goes out on SSE as `search.snapshot`, so results appear as they arrive. A run lives for 15 minutes after its last use. A grab fetches the NZB from the best source, falls back to the next one if that fails, and hands the bytes to `Engine.AddNZB`.

Design and numbers: [search.md](search.md).

## API, SSE and the embedded UI

- `internal/api` is a chi router. Everything under `/api` is JSON; every other path goes to `internal/webui`, which serves the React build embedded with `go:embed` (`web/embed.go`) and falls back to `index.html` for client-side routes.
- `GET /api/events` is one server-sent-events stream per browser tab. It carries `status` (once a second while anything is active), `job.updated`, `job.removed`, `queue.paused`, `history.added` and `search.snapshot`. The UI updates its TanStack Query cache from these events and never polls. After a reconnect it refetches what is on screen.
- The UI talks to the daemon only through the typed client in `web/src/api/`. A mock client with the same interface runs the UI without a daemon.

The full contract, with every route, payload and error text: [api.md](api.md).

## Auth

- **API key.** Every `/api` route except `GET /api/health` and the login/logout routes needs it. It comes from `api_key` in `config.yaml`, `DOWNSTREAM_API_KEY`, or a random 256-bit key that Downstream writes to `<data dir>/api_key` on the first start. API clients send it in the `X-Api-Key` header.
- **Browser session.** `EventSource` cannot send headers, so the UI trades the key once for a cookie (`POST /api/session`). The cookie is `HttpOnly`, `SameSite=Strict`, valid for 30 days, and contains no key, only an HMAC keyed with it. It survives a daemon restart; changing the API key ends every session.
- **Cross-site writes.** The `/api` router is wrapped in Go's `http.CrossOriginProtection`, so a POST, PUT, PATCH or DELETE from another website gets 403. Clients that send neither `Origin` nor `Sec-Fetch-Site` (curl, scripts) are not affected.
- Passwords, API keys and indexer URLs with `apikey=` are never logged.

Why this design and which alternatives were rejected: [ui-integration.md](ui-integration.md), "Browser auth".

## Where state lives

| Where | What | Edited by |
| --- | --- | --- |
| `config.yaml` and `DOWNSTREAM_*` | Listen address, data dir, API key, log level, tool paths | You, before the start; changes need a restart |
| `<data dir>/api_key` | The generated API key, mode 0600 | Downstream, once |
| `<data dir>/downstream.db` (SQLite) | Servers, indexers (with cached caps), categories, settings (paths, speed limit, cleanup), jobs with their files, resume bitmaps and stage timings, history, job logs, recent searches | The UI through the API, and the engine |
| Incomplete folder | Job directories while they download and post-process, and failed jobs | The engine |
| Completed folder | Finished jobs by category | Post-processing |

The rule: what you edit in the UI is in SQLite; what belongs to the installation and is read once at startup is in `config.yaml`. Server passwords and indexer API keys are stored as given in the database, so keep the data folder private.

The schema is in embedded migrations (`internal/store/migrations`), applied in order at startup.
