# REST and SSE API

The contract between the daemon (`internal/api`) and the web UI (`web/`). The UI's two clients implement it: the real client (`web/src/api/realClient.ts`) and the mock (`web/src/api/mock/`, `VITE_API_MOCK=1`). The TypeScript shapes in [`web/src/api/types.ts`](../web/src/api/types.ts) are the reference for every body below. Change this file, `types.ts` and both clients together.

Status: **final for D1**. It matches everything the finished prototype uses. M2 to M4 build against it; a change on either side goes through this file. Open points are listed at the end.

## Conventions

- Base path `/api`. JSON in and out (`Content-Type: application/json`), except NZB upload (multipart) and the event stream (SSE).
- Field names are camelCase.
- Sizes are bytes, speeds are bytes per second, durations are seconds (or milliseconds where the name says `Ms`), timestamps are RFC 3339 strings in UTC.
- IDs are opaque strings.
- Errors: non-2xx status with `{"error": "<plain-language message>"}`. The UI shows the message as is, so it must say what went wrong and, where possible, what to do. Status codes: 400 invalid input, 401 missing or wrong API key, 404 unknown id, 409 conflict (for example deleting the Default category), 500 internal, 502 an indexer could not deliver (grab), 503 the daemon is starting or stopping. A connection test that runs and fails is still 200 (see Settings).
- Authentication: every route except `GET /api/health` needs the API key (`X-Api-Key` header, see `internal/api`). How the browser gets it, and how SSE authenticates, is decided in M5.
- Secrets are write-only: server passwords and indexer API keys are never returned. Responses carry `hasPassword` / `hasApiKey` instead. Omitting the field on update keeps the stored value.

## Health and status

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/health` | | `{"status":"ok"}` (no auth) |
| GET | `/api/status` | | `Status` |
| GET | `/api/tools` | | `ToolStatus[]` (par2, unrar, 7z) |

`Status` is what the global status bar shows: current speed, the last 60 speed samples (one per second), paused flag, speed limit, active jobs, bytes left, ETA, the current stage of the top job, the download path with its free space, and a list of `StatusWarning`s (`no-server`, `server-login-failed`, `server-unreachable`, `disk-low`, `disk-full`), each with a plain message.

- `jobsActive` counts jobs in an active state (`downloading` through `cleaning`). `queueLeftBytes` is what is still to download, including queued and paused jobs. The status line shows them as "3 active · 514 GB left".
- `speedHistory` holds the last 60 samples, oldest first, one per second. The queue's speed chart and the status-line sparkline draw it; samples are 0 while paused.
- `ToolStatus` is what the daemon found at startup for each post-processing tool: `available`, the resolved `path`, the first line of its `version` output, and a plain `message` when it is missing ("unrar is not installed. Jobs with rar archives fail at the extract step."). A missing tool disables only its stage. Tools are looked up again only on restart. Added in M3; the UI shows it under Settings in M5.
- Warning messages are shown as they are, followed by a UI hint. Examples from the mock: "Login to Eweka failed. Downloads use your other servers.", "Downloads are paused: only 1.2 GB is free on /downloads/incomplete, and the current job needs about 8 GB."

## Queue

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/queue` | | `QueueSnapshot` (`jobs` sorted by `position`, `paused`) |
| PATCH | `/api/queue` | `{"paused": bool}` | 204 |
| PATCH | `/api/queue/{id}` | `{"paused"?, "position"?, "category"?}` | `Job` |
| DELETE | `/api/queue/{id}?deleteFiles=true\|false` | | 204 |
| GET | `/api/jobs/{id}` | | `JobDetail` (works for queued and finished jobs) |
| POST | `/api/nzb` | multipart: `files` (repeated), `category`, `paused`; or JSON `{"url", "category"?, "paused"?}` | `AddNzbResult` |

- `Job.state` is one of `queued`, `downloading`, `verifying`, `repairing`, `extracting`, `cleaning`, `completed`, `failed`, `paused`.
- `position` 0 is next. Setting `position` moves the job and renumbers the others. When a job leaves the queue, the others close the gap (0..n-1); the UI renumbers its cache on `job.removed`, so the daemon must number the same way.
- `etaSeconds` is set only for the downloading job; the ETA for the whole queue is `Status.etaSeconds`.
- `stageProgress` (0 to 1) is set during post-processing; `doneBytes`/`sizeBytes` cover the download.
- While the whole queue is paused, a job that was downloading keeps `state: "downloading"` with `speed: 0`. The UI shows it as "Waiting".
- `AddNzbResult.items` has one entry per uploaded file (or one for the URL) with either a `jobId` or an `error` ("This is not a valid NZB file.", "The link returned a web page, not an NZB. Check that it includes your indexer key."). One bad file does not stop the others.
- A job added by URL is named from the NZB's `<meta type="name">`, else the `Content-Disposition` file name, else the last path segment **without the query string**. Indexer links carry `apikey=` in the query, so the query never ends up in a job name, an error item or a log line. An uploaded file keeps its original name as the job name; only path elements, the `.nzb` / `.nzb.gz` extension, control and invisible formatting characters are removed, and the name is cut to 255 bytes. Folder names are sanitized separately, so a name like `What If?` is safe to show.
- `JobDetail` holds the files (with par2 recovery volumes and whether they are held back), articles per server, stage timings, the stage log, the output path, and for failed jobs a plain `failureReason` plus the raw tool output.

## History

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/history?status=&category=&text=&cursor=&limit=` | | `HistoryPage` (`items`, `nextCursor`, `failedCount`) |
| POST | `/api/history/{id}/retry` | `{"stage"?: "download"\|"repair"\|"extract"}` | `Job` (the job is back in the queue) |
| DELETE | `/api/history/{id}?deleteFiles=true\|false` | | 204 |

Newest first. `failedCount` drives the "Failed (n)" filter and the navigation badge; it respects the `category` and `text` filters but ignores `status`, so the count stays visible while "Completed" is selected.

Retry puts the job back at the end of the queue under the same id and removes the history item. `download` starts at `queued` and fetches only what is missing; `repair` starts at `verifying`; `extract` at `extracting` (details in [postproc.md](postproc.md)). 409 when the job is not failed, or when the stage is later than where the job failed (`repair` needs a failure in verifying or later, `extract` one in extracting or cleaning), or when the stored job is damaged and cannot be loaded (the job fails again with that reason). `DELETE` with `deleteFiles=true` removes the output folder of a completed job, or the job folder in the incomplete path of a failed one. The files go first: if removing them fails the answer is 500 and the history item is still there, so the call can be repeated. When there is nothing safe to remove (no recorded output path, a path outside the configured completed or incomplete folder, no paths set), the files are kept, a warning goes to the log, and the answer is still 204 so the item does not get stuck. 409 when the job is still in the queue; 404 for an unknown id.

A history item's `id` is also its job id: `GET /api/jobs/{id}` returns the `JobDetail` of finished and failed jobs, so the same detail drawer serves Queue and History.

## Search

| Method | Path | Body | Response |
|---|---|---|---|
| POST | `/api/search` | `{"query", "sort": "relevance"\|"age"\|"size"\|"grabs"}` | `SearchSnapshot` |
| GET | `/api/search/{id}` | | `SearchSnapshot` |
| POST | `/api/search/{id}/indexers/{indexerId}/retry` | | `SearchSnapshot` |
| POST | `/api/search/grab` | `GrabRequest` (`resultId`, `category`?, `paused`?) | `Job` |
| GET | `/api/search/recent` | | `RecentSearch[]` (last 10) |
| GET | `/api/search/saved` | | `SavedSearch[]` |

How a search runs:
1. `POST /api/search` starts the fan-out and returns at once with every indexer in state `searching` (or with results already cached). The UI posts again each time the Search page opens with a query (also after navigating back), so the daemon should answer repeats from its result cache instead of asking every indexer again.
2. Each time an indexer answers, fails or times out, the daemon sends a `search.snapshot` event with the full snapshot. `running` turns false when every indexer is done. Every snapshot carries a `revision` that grows with each change; the POST response and the events can arrive in either order, and the UI keeps the higher revision.
3. `GET /api/search/{id}` returns the latest snapshot (for reloads and reconnects). An expired or unknown id is 404 with "This search has expired. Run it again."; the UI keeps the last snapshot it has, and pressing Enter in the query runs it again.

- `indexers[]`: one `IndexerSearchStatus` per enabled indexer the search asks (`indexer:` narrows the set): `searching`, `done` (with `resultCount`), `failed` or `timeout` (with a plain `error`). A failing indexer never fails the search.
- `results[]`: deduplicated releases. Each has every `sources[]` entry (indexer, grabs, published date, details URL; the UI only links `http`/`https` URLs), the parsed `info` (resolution, source, codec, HDR, audio, group, season, episode, year), the `suggestedCategory`, and the `alreadyDownloaded` / `inQueue` flags.
- `facets[]`: values with counts and the operator text that selecting the value adds to the query (`res:1080p`). The UI only edits the query text; the query is always the full truth.
- `problems[]`: parts of the query the parser could not use, as `start`/`end` offsets in **UTF-16 code units** (what JavaScript string indices use; Go must convert from byte offsets) plus a message ("size: needs a number with a unit, like 2GB"). The search still runs; the bad part counts as free text.
- `grab` fetches the NZB from the best source and queues it in `category` (default: `suggestedCategory`). When a source fails, the next source is tried; when all fail the answer is 502 with a plain message. An expired search is 404 like `GET /api/search/{id}`. An unknown `category` (or a suggested category that no longer exists) is 400, as for `POST /api/nzb`; 503 while the search service or the engine is starting or stopping; 500 when the engine cannot queue an NZB that was fetched (details in the log).
- `POST /api/search` with an empty query is 400; with no enabled indexer it is 409 ("Add an indexer in Settings to search.").
- A search and its snapshot are kept 15 minutes after their last use (POST of the same query and sort, GET, retry, grab); indexer answers are cached for 15 minutes. Details in [search.md](search.md).

## Settings

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/servers` | | `Server[]` (by priority) |
| POST | `/api/servers` | `ServerInput` | `Server` |
| PUT | `/api/servers/{id}` | `ServerInput` | `Server` |
| DELETE | `/api/servers/{id}` | | 204 |
| POST | `/api/servers/{id}/test` | | `ServerTestResult` |
| POST | `/api/servers/test` | `ServerInput` (unsaved) | `ServerTestResult` |
| GET | `/api/indexers` | | `Indexer[]` |
| POST | `/api/indexers` | `IndexerInput` | `Indexer` |
| PUT | `/api/indexers/{id}` | `IndexerInput` | `Indexer` |
| DELETE | `/api/indexers/{id}` | | 204 |
| POST | `/api/indexers/{id}/test` | | `IndexerTestResult` (with `caps`) |
| POST | `/api/indexers/test` | `IndexerInput` (unsaved) | `IndexerTestResult` |
| GET | `/api/categories` | | `Category[]` |
| POST | `/api/categories` | `CategoryInput` | `Category` |
| PUT | `/api/categories/{id}` | `CategoryInput` | `Category` |
| DELETE | `/api/categories/{id}` | | 204; 409 for the Default category |
| GET | `/api/settings/paths` | | `Paths` (each with free space and writable flag) |
| PUT | `/api/settings/paths` | `PathsInput` | `Paths` |
| GET | `/api/settings/downloads` | | `DownloadSettings` |
| PUT | `/api/settings/downloads` | `DownloadSettings` | `DownloadSettings` |

- A passing server test returns `ok: true` and `connections`, the number of connections that opened (up to the configured count); the UI says "Connected and logged in with 8 connections." When fewer open than configured, the test still passes and the message is "Connected and logged in, but only 6 of 8 connections opened."
- A test that runs but fails is still `200` with `ok: false`, an `error` code and a plain `message` (`unreachable`, `tls`, `login-rejected`, `too-many-connections` for servers; `unreachable`, `key-rejected`, `not-newznab` for indexers). Non-2xx means the test itself could not run.
- `Server.status`: `ok`, `login-failed`, `unreachable`, `untested`, `disabled`. `Indexer.status`: `ok`, `key-rejected`, `unreachable`, `untested`, `disabled`.
- Indexer URLs are stored without the API key: an `apikey` query parameter is removed and becomes the key when `apiKey` is not given. An empty `apiKey` counts as not given (keeps the stored key). A URL with a user name or password is rejected (400). Logs never contain the key (CLAUDE.md).

## Events: `GET /api/events` (SSE)

One long-lived stream per browser tab. The SSE event name is the `type`, `data` is JSON.

| Event | Data | When |
|---|---|---|
| `status` | `Status` | Once a second while anything is active, and on every change otherwise |
| `job.updated` | `Job` | Progress (at most once a second per job), state changes, reorder, category change, new job |
| `job.removed` | `{"id"}` | Job left the queue (finished, failed or deleted) |
| `queue.paused` | `{"paused"}` | Global pause or resume |
| `history.added` | `HistoryItem` | A job finished or failed |
| `search.snapshot` | `SearchSnapshot` | An indexer of a running search answered, failed or timed out |

- Every state change of a job is saved before it is published (CLAUDE.md, job states).
- The stream sends no initial dump; see the refetch rule below.
- `job.updated` carries the `Job` only. Files, stages and the log come from `GET /api/jobs/{id}`; when a `job.updated` changes a job's `state`, an open detail view fetches it again.
- The UI never polls. It shows `connecting` until the stream first opens, `reconnecting` while the browser retries after a drop, and `offline` after about 10 seconds without a connection. Every time the stream (re)opens, the UI refetches what is on screen, because events sent before that are lost.

## Decisions

- **NZB by URL:** `POST /api/nzb` with a URL fetches from any host the daemon can reach, internal ones included. That is deliberate: the route needs the API key, and the daemon belongs to the person who has it. The daemon never forwards its own `X-Api-Key` upstream and never logs the query string; some indexers put their key in the path, so logs keep only scheme, host and path.

## Open points

- **Auth for the browser and SSE (M5):** `EventSource` cannot set headers. Options: a session cookie set from the API key, or a short-lived token. The key must never appear in a URL.
- **Snapshot size:** every `search.snapshot` carries all results and facets. Fine for a few hundred results; if it gets heavy, send only changed indexers and fetch results separately.
- **Settings changes:** no event tells other open tabs that servers, indexers or categories changed. The UI refetches after its own writes. Add a `settings.changed` event if multi-tab sync matters.
- **Retry stage:** `retryJob` takes `download`, `repair` or `extract`, while `HistoryItem.failedStage` is a job state (`repairing`, ...). The UI maps between them; a `retryStage` field on `HistoryItem` would remove that.
- **Testing an edited server or indexer:** a test takes either a saved id or unsaved input without the secret. Editing a saved entry and testing before saving needs both: proposal `{ id, input }` meaning "use these fields, fall back to the stored secret".
- **Server order:** the UI renumbers priorities and sends one `PUT /api/servers/{id}` per changed server. A single `PUT /api/servers/order` would avoid half-applied reorders.
- **Status after a passing test:** a server created right after a passing test still starts as `untested`. The daemon could test on create, or keep the last test result for the same input.
- **par2 behaviour setting (decided in M3):** no setting. Recovery volumes are always held back and fetched as par2 asks; repair runs only when needed. A category with post-processing off still verifies and repairs, but does not extract or delete anything. `docs/ux-flows.md` still lists the setting under Downloads; drop it there in M5.
- **Path checks:** free space and writability are only known for saved paths. A check endpoint would give feedback while typing.
- **Large queues:** `GET /api/queue` returns every job. If 500+ jobs get slow, add paging then, not before.
