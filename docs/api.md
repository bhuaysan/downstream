# REST and SSE API

The contract between the daemon (`internal/api`) and the web UI (`web/`). The UI's two clients implement it: the real client (`web/src/api/realClient.ts`) and the mock (`web/src/api/mock/`, `VITE_API_MOCK=1`). The TypeScript shapes in [`web/src/api/types.ts`](../web/src/api/types.ts) are the reference for every body below. Change this file, `types.ts` and both clients together.

Status: **M5 contract**, built; the login (M8), block accounts (M12) and statistics (M13) are added. The daemon and the web UI both follow it. It was checked against the code at the end of M5; the reasons for the changes are in [ui-integration.md](ui-integration.md). A change on either side goes through this file. Open points are listed at the end.

## Conventions

- Base path `/api`. JSON in and out (`Content-Type: application/json`), except NZB upload (multipart) and the event stream (SSE).
- Field names are camelCase.
- Sizes are bytes, speeds are bytes per second, durations are seconds (or milliseconds where the name says `Ms`), timestamps are RFC 3339 strings in UTC.
- IDs are opaque strings.
- Errors: non-2xx status with `{"error": "<plain-language message>"}`. The UI shows the message as is, so it must say what went wrong and, where possible, what to do. Status codes: 200, 201 for a `POST` that creates a server, indexer or category, 204 for no body; 400 invalid input, 401 missing or wrong API key or session, 403 a write from another website (see Session below), 404 unknown id, 405 wrong method, 409 conflict (for example deleting the Default category), 413 body too large (1 MiB JSON, 100 MiB NZB upload), 415 `POST /api/nzb` with a body that is neither multipart nor JSON, 500 internal, 502 an indexer could not deliver (grab), 503 the daemon is starting or stopping. A connection test that runs and fails is still 200 (see Settings).
- A 404 for an unknown id says what is gone ("This job is no longer in the queue.", "This server no longer exists."), not a bare "not found". A 500 says "Something went wrong in Downstream. The log has the details." The exact texts are in "Error texts" below.
- Authentication: every route except `GET /api/health`, `GET /api/auth`, `POST /api/session`, `DELETE /api/session` and `POST /api/setup/login` needs either the API key in the `X-Api-Key` header (API clients such as Sonarr) or the browser session cookie `downstream_session`, unless the login mode is `off` (see "Login" below). A present `X-Api-Key` header decides alone in every mode: a wrong or empty one is 401 even when a valid cookie is also sent or the login is off. Without the header, the login mode and then the cookie decide. The key is never accepted in a URL. The one exception is the SABnzbd API at `/api` itself (see "SABnzbd API" below), which takes its own, separate key in the query string. Unknown routes need the same auth, so without it they answer 401, not 404. Writes from another website are refused with 403 before auth runs; see "Session" below and [ui-integration.md](ui-integration.md).
- Security headers: every response, the web UI's and the API's, carries `Content-Security-Policy: default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff` and `Referrer-Policy: same-origin`. The policy allows what the built UI loads (its own module script, stylesheet, font and favicon; `fetch` and `EventSource` to the same origin); the UI has no inline scripts or styles and no `data:` URLs, and other sites cannot frame it. `same-origin` rather than `no-referrer`, because under `no-referrer` a browser sends `Origin: null` on its own writes, which the origin check refuses when `Sec-Fetch-Site` is missing.
- Secrets are write-only: server passwords and indexer API keys are never returned. Responses carry `hasPassword` / `hasApiKey` instead. Omitting the field on update keeps the stored value.

## Health and status

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/health` | | `{"status":"ok"}` (no auth) |
| GET | `/api/auth` | | `AuthInfo` (no auth) |
| POST | `/api/session` | `{"username", "password"}` or `{"apiKey"}` | 204 + session cookie; 401 wrong credentials; 429 too many failed logins; 400 bad JSON; 408 body too slow; 413 body too large (no auth) |
| GET | `/api/session` | | 204 when authenticated, else 401 |
| DELETE | `/api/session` | | 204, clears the cookie (no auth) |
| POST | `/api/setup/login` | `LoginInput` | 204 + session cookie; 409 when setup is over; 400 invalid input or mode `off`; 408 body too slow; 413 body too large (no auth) |
| GET | `/api/status` | | `Status` |
| GET | `/api/tools` | | `ToolStatus[]` (par2, unrar, 7z) |

`Status` is what the global status bar shows: current speed, the last 60 speed samples (one per second), paused flag, speed limit, active jobs, bytes left, ETA, the current stage of the top job, the download path with its free space (no longer shown by the UI), and a list of `StatusWarning`s (`no-server`, `server-login-failed`, `server-unreachable`, `server-quota-low`, `server-quota-used-up`, `disk-low`, `disk-full`, `job-paused`), each with a plain message. The block account warnings (M12, [block-accounts.md](block-accounts.md)): `server-quota-low` when less than 10 % of a server's block is left, for example "Blocknews has 38 GB left of its 500 GB block."; `server-quota-used-up` when the block is used up and the server was stopped, for example "Blocknews has used up its 500 GB block. Downloads go on with your other servers. Top up the block and update the amount in Settings." A server has at most one of the two, and neither while it has a login or reachability warning. `subjectId` is the server id for server warnings, the job id for `job-paused`, else null.

### Session

The web UI cannot send `X-Api-Key` on the event stream, so it logs in once and gets a cookie. `POST /api/session` takes either `{"username", "password"}` or `{"apiKey"}`:
- User name and password work only in login mode `password`. The user name is compared exactly (after trimming), the password against the stored hash. A wrong pair, or a pair in another mode, is 401 "That user name or password is not right."
- The API key works in every mode, as the way back in after a forgotten password. A wrong key is 401 "That API key is not right. It is in the file api_key in Downstream's data folder, or api_key in config.yaml."
- A body with neither, or with both, is 400 "Send a user name and password, or the API key."
- After 10 failed logins within one minute (counted for the whole daemon, not per address), further `POST /api/session` requests are 429. Logins still being checked count against the 10, so parallel requests cannot get more than 10 guesses into a minute. The answer is "Too many failed logins. Wait a minute and try again." until the oldest failure is a minute old. A 429 does not count as a failure. The body is read and checked first, so a malformed body is 400 (or 413) even then, and only a well-formed login is 429.
- `POST /api/session` and `POST /api/setup/login` wait at most 5 seconds for the whole request body. A body that is not in by then is 408 "The request body did not arrive in time. Try again." It holds no slot of the failed-login limit and counts as no failure, so slow or stalled clients cannot lock others out.

A successful login answers 204 and sets `downstream_session` (`Path=/api`, `HttpOnly`, `SameSite=Strict`, 30 days, `Secure` as below). `GET /api/session` answers 204 or 401 (always 204 in mode `off`); the UI calls it when the event stream closes, to tell "logged out" from "daemon down". `DELETE /api/session` clears the cookie. Changing the API key or the login settings ends every session; `PUT /api/settings/login` and `POST /api/setup/login` give the browser that sent them a fresh cookie. The web UI shows its own short texts under the login fields ("That user name or password doesn't match.", "That API key doesn't match.").

**`Secure` flag.** The session cookie is `Secure` when the request came in over the daemon's own TLS, or when the request's TCP peer address (`RemoteAddr`) is in the startup setting `trusted_proxies` (`config.yaml`, or `DOWNSTREAM_TRUSTED_PROXIES` as a comma-separated list; IPs or CIDRs, empty by default) and its `X-Forwarded-Proto` is `https` (one value, ASCII case-insensitive, surrounding spaces ignored; a comma list or any other value counts as not https). From any other peer `X-Forwarded-Proto` is ignored. Nothing else is read from forwarded headers: `X-Forwarded-For`, `Forwarded` and `X-Real-IP` never change the client address, the origin check or the login limiter. The rule covers every response that sets the cookie (`POST /api/session`, `POST /api/setup/login`, `PUT /api/settings/login`) and the clearing cookie of `DELETE /api/session`.

### Login

`AuthInfo` is `{"mode": "password" | "apikey" | "off" | "setup"}`, from `GET /api/auth` without auth, so the UI knows what to show before anyone is logged in:
- `password`: a user is set up. The login page asks for user name and password and offers the API key instead.
- `off`: no login. Every route that needs auth passes without a cookie. `X-Api-Key` still decides when sent.
- `apikey`: nothing is set up, but the install is not empty (an install from before M8). Login with the API key only; Settings offers to set up a user.
- `setup`: nothing is set up and the install is empty: no server, no indexer, no job in the queue or history, no search history, no category besides Default and no stored setting (speed limit, paths, cleanup, SABnzbd key; the session secret does not count). That is a fresh install. The UI opens the first-run setup, whose first step calls `POST /api/setup/login`. Routes other than the open ones still need the API key or a cookie.

`LoginInput` is `{"mode": "password" | "off", "username"?: string, "password"?: string}`. `LoginSettings` is `{"mode": "password" | "off" | "apikey", "username": string}` (`username` is "" unless the mode is `password`); the password and its hash are never returned.

- `POST /api/setup/login` works only while `AuthInfo.mode` is `setup`, otherwise 409 "Setup is already done. Log in instead." The 409 is checked before the body is validated or a password hashed, so a closed setup costs no hashing. Mode `off` is 400 "The first-run setup needs a user name and password. You can switch the login off later in Settings.": the first-run setup always sets a password (M11), and only `PUT /api/settings/login` can turn the login off. It saves `LoginInput` and answers 204 with a session cookie, so the next setup steps run logged in.
- `GET /api/settings/login` returns `LoginSettings`. `PUT /api/settings/login` takes `LoginInput` and answers with the new `LoginSettings` plus a fresh cookie for this browser; every other session ends. A logged-in browser may change it without the current password, because the API key login has to be able to set a new one.
- Rules for `LoginInput`, each a 400 ([Error texts](#error-texts)): `mode` must be `password` or `off`. In mode `password` the user name is trimmed and must be 1 to 64 characters without control characters. The password must be 8 to 256 bytes; it is required unless a password is already stored (`PUT` only), and an omitted or empty password keeps the stored one. In mode `off` (`PUT` only; setup refuses it, see above), `username` and `password` are ignored and the stored user and password are dropped.
- Passwords are stored as PBKDF2-SHA256 hashes (600 000 iterations, 16-byte random salt). Neither the password nor the hash is ever logged.

**Origin check.** Every route under `/api`, `POST /api/session` included, runs `http.CrossOriginProtection` before auth. A `POST`, `PUT`, `PATCH` or `DELETE` is refused with 403 "This request came from another website and was blocked." when:
- its `Sec-Fetch-Site` header is present and is not `same-origin` or `none`. That includes `same-site`: another port on the same host is refused too; or
- it has no `Sec-Fetch-Site` header and its `Origin` host differs from its `Host` header.

A request with neither header (curl, Sonarr, Go clients) passes, and so do `GET`, `HEAD` and `OPTIONS`. The check runs before auth, so a cross-site write without a session gets 403, not 401. It applies whatever the auth is, including a request with an `X-Api-Key` header.

- `jobsActive` counts jobs in an active state (`downloading` through `cleaning`), not `queued` or `paused` ones. `queueLeftBytes` is what is still to download, including queued and paused jobs. `currentStage` is the state of the first job in queue order that is in an active state, null when none is. Queued and paused jobs are not active. The run bar shows them as "3/5 active" (active out of active plus queued and paused) and "514 GB left".
- `speedHistory` holds up to the last 60 samples, oldest first, one per second; it is shorter during the first minute after start. The queue's speed chart and the status-line sparkline draw it; samples are 0 while paused.
- `ToolStatus` is what the daemon found at startup for each post-processing tool: `available`, the resolved `path`, the first line of its `version` output, and a plain `message` when it is missing ("unrar is not installed. Jobs with rar archives fail at the extract step."). A missing tool disables only its stage. Tools are looked up again only on restart. Added in M3; the UI shows it under Settings in M5.
- `job-paused`: one per job the engine paused on its own because its files changed on disk (job folder removed, file replaced, failed fsync or close). Message: "*Name* was paused: its folder was removed from the disk." when the job folder is gone, else "*Name* was paused: its files on disk changed or could not be saved." The job also carries `pausedReason`. Resuming the job is the user's call. The warning comes from `pausedReason`, which is saved with the job: after a restart the job stays `paused` and the warning is shown again until it is resumed.
- Warning messages are shown as they are, followed by a UI hint. Examples from the mock: "Login to Eweka failed. Downloads use your other servers.", "Downloads are paused: only 1.2 GB is free on /downloads/incomplete, and the current job needs about 8 GB."

## Queue

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/queue` | | `QueueSnapshot` (`jobs` sorted by `position`, `paused`, `seq`) |
| PATCH | `/api/queue` | `{"paused": bool}` | 204 |
| PATCH | `/api/queue/{id}` | `{"paused"?, "position"?, "category"?}` | `Job` |
| DELETE | `/api/queue/{id}?deleteFiles=true\|false` | | 204 |
| GET | `/api/jobs/{id}` | | `JobDetail` (works for queued and finished jobs) |
| POST | `/api/nzb` | multipart: `files` (repeated), `category`, `paused`; or JSON `{"url", "category"?, "paused"?}` | `AddNzbResult` |

- `Job.state` is one of `queued`, `downloading`, `verifying`, `repairing`, `extracting`, `cleaning`, `completed`, `failed`, `paused`.
- `QueueSnapshot.seq` is the `seq` of the last event (see Events) the snapshot already reflects; 0 before the daemon sent any. The daemon reads it together with the jobs, so no event falls between the two. A `GET` that answers late can be older than events the UI has already applied; the UI keeps the highest `seq` it has seen from queue events and drops a fetched snapshot with a lower `seq`, keeping its cache, which already holds those events.
- `position` 0 is next. Setting `position` moves the job and renumbers the others. When a job leaves the queue, the others close the gap (0..n-1); the UI renumbers its cache on `job.removed`, so the daemon must number the same way.
- `etaSeconds` is set only for the downloading job; the ETA for the whole queue is `Status.etaSeconds`.
- `stageProgress` (0 to 1) is set during post-processing; `doneBytes`/`sizeBytes` cover the download.
- While the whole queue is paused, a job that was downloading keeps `state: "downloading"` with `speed: 0`. The UI shows it as "Waiting".
- `pausedReason`: null unless the engine paused the job itself (see `job-paused` under Status); then a plain sentence why, for example "The folder of this job was removed from the disk." or "A file of this job was removed or replaced on disk while it was downloading." Resuming clears it. It is saved with the job, so it survives a restart while the job stays `paused`.
- `PATCH /api/queue/{id}` is 409 "The job is no longer in the queue." when the job finished meanwhile, and when `paused: true` is sent for a job that is cleaning or finishing (queued, downloading, verifying, repairing and extracting jobs can be paused; a paused post-processing job starts again at `verifying` when resumed); 400 for an unknown `category`.
- `deleteFiles` must be `true` or `false` (400 otherwise; absent means false).
- `AddNzbResult.items` has one entry per uploaded file (or one for the URL), in upload order, each with either a `jobId` or an `error`: "This is not a valid NZB file.", "The NZB file is too large.", "The link returned a web page, not an NZB. Check that it includes your indexer key.", "Could not reach the URL.", "The URL answered with HTTP 404 Not Found." (any non-2xx answer gives its status line), "The download was interrupted.", "The URL could not be used.", and "Could not add the NZB. See the Downstream log." when the engine cannot queue it. One bad file does not stop the others. `name` is the job name (for an error item, the file name or the URL's last path segment, without extension). The whole request is 400 for an unknown `category`, a URL that is not `http`/`https`, or an upload without files; 413 over 100 MiB; 415 for another content type. Uploads may be `.nzb` or `.nzb.gz`; the content decides, not the extension.
- A job added by URL is named from the NZB's `<meta type="name">`, else the `Content-Disposition` file name, else the last path segment **without the query string**, cut at its first `&` or `;`. Indexer links carry `apikey=` in the query, and some carry the key in the path (`…/getnzb/abc.nzb&i=1&r=KEY`, no `?`), so neither the query nor what follows `&` or `;` ends up in a job name or an error item. Log lines keep only the scheme and host of the link, never its path or query. An uploaded file keeps its original name as the job name; only path elements, the `.nzb` / `.nzb.gz` extension, control and invisible formatting characters are removed, and the name is cut to 255 bytes. Folder names are sanitized separately, so a name like `What If?` is safe to show.
- `JobDetail` holds the files (with par2 recovery volumes and whether they are held back), articles per server, stage timings, the stage log, the output path, and for failed jobs a plain `failureReason` plus the raw tool output.
- `JobDetail.stages` lists the stages in the order they ran, and a stage can repeat: the smart par2 loop goes `downloading` → `verifying` → `downloading` → … when it fetches more recovery volumes. A finished job ends with a `completed` or `failed` entry whose duration is 0 s.

## History

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/history?status=&category=&text=&cursor=&limit=` | | `HistoryPage` (`items`, `nextCursor`, `failedCount`); `limit` 1–200, default 50 |
| POST | `/api/history/{id}/retry` | `{"stage"?: "download"\|"repair"\|"extract"}` | `Job` (the job is back in the queue) |
| DELETE | `/api/history/{id}?deleteFiles=true\|false` | | 204 |

Newest first. A bad `status`, `limit` or `cursor` is 400. `category` matches case-insensitively. `failedCount` drives the "Failed (n)" filter and the navigation badge; it respects the `category` and `text` filters but ignores `status`, so the count stays visible while "Completed" is selected.

`retryStages` on `HistoryItem` and `JobDetail` lists the retries that can help, in order (`download`, `repair`, `extract`); empty for completed jobs. The UI offers exactly these and no longer maps `failedStage` itself. `download` is left out when the job has damaged articles and failed before extracting: a download retry fetches only missing articles, so the damaged ones would fail it again. A retry with a stage that is not listed is 409.

Retry puts the job back at the end of the queue under the same id and removes the history item. `download` starts at `queued` and fetches only what is missing; `repair` starts at `verifying`; `extract` at `extracting` (details in [postproc.md](postproc.md)). 409 when the job is not failed, or when the stage is later than where the job failed (`repair` needs a failure in verifying or later, `extract` one in extracting or cleaning), or when the stored job is damaged and cannot be loaded (the job fails again with that reason). `DELETE` with `deleteFiles=true` removes the output folder of a completed job, or the job folder in the incomplete path of a failed one. The folders are the ones in effect, as `GET /api/settings/paths` shows them: when no paths were ever saved, that is the default folders under the data dir. The files go first: if removing them fails the answer is 500 and the history item is still there, so the call can be repeated. When there is nothing safe to remove (no recorded output path, a path outside the completed or incomplete folder), the files are kept, a warning goes to the log, and the answer is still 204 so the item does not get stuck. 409 when the job is still in the queue; 404 for an unknown id.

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

A repeated `POST /api/search` that reuses a live run recomputes `inQueue` and `alreadyDownloaded` like `GET`, so a job grabbed or finished since the last answer shows up.

- `indexers[]`: one `IndexerSearchStatus` per enabled indexer the search asks (`indexer:` narrows the set): `searching`, `done` (with `resultCount`), `failed` or `timeout` (with a plain `error`). A failing indexer never fails the search.
- `results[]`: deduplicated releases. Each has every `sources[]` entry (indexer, grabs, published date, details URL; the UI only links `http`/`https` URLs). `SearchResult.publishedAt` is the earliest post date of its sources; `ReleaseSource.publishedAt` and `SearchResult.publishedAt` are null when the indexer sent no date. Sorting by age puts results without a date last. Each result also has the parsed `info` (resolution, source, codec, HDR, audio, group, season, episode, year), the `suggestedCategory`, and the `alreadyDownloaded` / `inQueue` flags.
- `facets[]`: values with counts and the operator text that selecting the value adds to the query (`res:1080p`). The UI only edits the query text; the query is always the full truth.
- `problems[]`: parts of the query the parser could not use, as `start`/`end` offsets in **UTF-16 code units** (what JavaScript string indices use; Go must convert from byte offsets) plus a message ("size: needs a number with a unit, like 2GB"). The search still runs; the bad part counts as free text.
- `grab` fetches the NZB from the best source and queues it in `category` (default: `suggestedCategory`). When a source fails, the next source is tried; when all fail the answer is 502 with a plain message. An expired search is 404 like `GET /api/search/{id}`. An unknown `category` (or a suggested category that no longer exists) is 400, as for `POST /api/nzb`; 503 while the search service or the engine is starting or stopping; 500 when the engine cannot queue an NZB that was fetched (details in the log).
- `POST /api/search` with an empty query is 400 ("Type something to search for."), with an unknown `sort` 400; with no enabled indexer it is 409 ("Add an indexer in Settings to search."). The query is trimmed.
- `POST /api/search/{id}/indexers/{indexerId}/retry` with an expired search is 404 like `GET /api/search/{id}`.
- `GET /api/search/saved` always returns `[]` until saved searches exist (the mock has fixtures for the UI).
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
| GET | `/api/settings/sabnzbd` | | `SabnzbdSettings` |
| POST | `/api/settings/sabnzbd/key` | | `SabnzbdSettings` with a new key |
| GET | `/api/settings/login` | | `LoginSettings` |
| PUT | `/api/settings/login` | `LoginInput` | `LoginSettings` + fresh session cookie |

- `POST` on servers, indexers and categories answers 201 with the created item. `PUT` and `DELETE` of an unknown id are 404. Invalid input is 400 with a plain message (servers: empty name or host, port outside 1–65535, connections outside 1–100, a negative priority, `quotaBytes` or `quotaUsedBytes`; indexers: a URL that is not `http`/`https`, carries a user name or password or has `;` in its query; categories: empty or duplicate name (409), a `folder` that is not a plain relative folder).
- `PUT /api/settings/downloads` needs both fields (400 otherwise). `speedLimit` is bytes per second: null or 0 means no limit, and a negative number is 400. It is 503 while the engine is starting or stopping. The web UI shows the field as "Empty or 0 means no limit."
- `/api/settings/paths`: `GET` returns each folder with `freeBytes` (null when the space is unknown) and `writable`. Both are checked live on each call; the writability check creates and removes a probe file. `PUT` takes `incomplete` and `completed` (required) and `watch`, and answers with the new `Paths`. Rules, each a 400 with a plain message ([Error texts](#error-texts)):
  - every path is absolute and has no `..` element;
  - `incomplete` and `completed` differ, and neither is inside the other;
  - an existing folder must be a writable directory; a missing one is created, and needs a writable existing parent. A folder that cannot be written to is 400, not stored.
- `completed` and `watch` apply at once: post-processing that starts afterwards moves into the new completed folder, and the watch folder is scanned on the new path. A `watch` of null, missing or "" turns the watch folder off.
- `incomplete` can only change while the queue is empty: 409 "Finish or remove the jobs in the queue before you move the incomplete folder." otherwise. Sending the folder that is already in use is not a change, so it is never 409.
- A passing server test returns `ok: true` and `connections`, the number of connections that opened (up to the configured count); the UI says "Connected and logged in with 8 connections." When fewer open than configured, the test still passes and the message is "Connected and logged in, but only 6 of 8 connections opened."
- A test that runs but fails is still `200` with `ok: false`, an `error` code and a plain `message` (`unreachable`, `tls`, `login-rejected`, `too-many-connections` for servers; `unreachable`, `key-rejected`, `not-newznab` for indexers). Non-2xx means the test itself could not run.
- A test of a saved server that finds no free connection (the provider's 400 greeting, `too-many-connections`) is still `200` with `ok: false`, but the stored status and `lastTestedAt` stay as they were, and nothing is reloaded. The message is "The server allows no more connections right now. Downstream or another news reader is using them, so this test could not open its own." This happens when the engine already holds the provider's connections. An unsaved server gets the general message "The server has no free connection for this account. Close other news readers and try again." and nothing is stored.
- `Server.status`: `ok`, `login-failed`, `unreachable`, `untested`, `quota-used-up`, `disabled`. `quota-used-up` is saved by the engine when the block is used up (M12); `disabled` wins over every stored status.
- **Block accounts (M12).** `Server.quotaBytes` is the size of a prepaid block in bytes, 0 for no block. `Server.quotaUsedBytes` is how much of it is used: Downstream adds the article bytes it receives from the server at each resume checkpoint (only while `quotaBytes` is above 0), and the owner corrects it from the provider's account page. What is left is `quotaBytes - quotaUsedBytes`; at 0 or below the block is used up. `ServerInput.quotaBytes` and `ServerInput.quotaUsedBytes` are optional: omitted (or null) keeps the stored value on `PUT` and means 0 on `POST`. A negative value is 400; a fraction is not valid JSON for the field (400, the generic JSON text). `quotaUsedBytes` above `quotaBytes` is allowed (the provider may count more than Downstream). Raising `quotaBytes` or lowering `quotaUsedBytes` so that something is left starts a used-up server again; a passing connection test alone does not, and it leaves the status at `quota-used-up` while the block is used up. Clients send `quotaUsedBytes` only when the owner changed it: sending the loaded value overwrites the bytes booked since it was loaded. The UI shows sizes in decimal GB and TB (1 GB = 10⁹ bytes), as providers do.
- `Server.usage` is `{todayBytes, monthBytes, totalBytes}`: the article bytes Downstream received from this server today, this calendar month (both in the daemon's local time zone, `TZ`) and since M12 was installed or statistics were last reset. It is never null; a server with no downloads has zeros. It counts what the engine saved at its checkpoints, so it is a little below the provider's count: 430 replies, unusable bodies and the last seconds before a crash are not counted. Deleting jobs, history or the server keeps the stored days (they feed the statistics, see "Statistics"); "Reset statistics" (`DELETE /api/stats`) clears them, so `usage` starts again at zero while `quotaUsedBytes` stays.
- A server with a block (`quotaBytes` above 0) whose login is rejected gets the hint "If the block is used up, top it up and update the amount in Settings." after the usual text, both in the `server-login-failed` warning and in a failed `login-rejected` test (saved or unsaved input). Downstream does not guess from the provider's reply text. `Indexer.status`: `ok`, `key-rejected`, `unreachable`, `untested`, `disabled`.
- `SabnzbdSettings` is `{"apiKey": string}`: the key Sonarr, Radarr and Prowlarr enter for the SABnzbd API. It is created on first use and stored in SQLite. Unlike server passwords and indexer keys it is returned, because the user has to copy it; it only opens the SABnzbd API. `POST /api/settings/sabnzbd/key` replaces it with a new random key (32 hex characters, like SABnzbd's) and the old one stops working at once. The UI asks before regenerating, because every connected app then needs the new key.
- Indexer URLs are stored without the API key: an `apikey` query parameter is removed and becomes the key when `apiKey` is not given. An empty `apiKey` counts as not given (keeps the stored key). A URL with a user name or password is rejected (400). Logs never contain the key (CLAUDE.md).

## Statistics

| Method | Path | Body | Response |
|---|---|---|---|
| GET | `/api/stats?range=&bucket=` | | `Stats` |
| DELETE | `/api/stats` | | 204 |

The Statistics page under Settings (M13). Statistics are durable: deleting history entries, jobs, servers or indexers does not shrink them; only `DELETE /api/stats` clears them. Days are calendar days in the daemon's local time zone (`TZ`), written `YYYY-MM-DD`.

- `range` is `7d`, `30d`, `90d`, `1y` or `all`; absent means `30d`. A range ends today and includes it (`7d` is today and the six days before).
- `bucket` is `day`, `week` or `month`; absent means the range's default: `day` for `7d` and `30d`, `week` for `90d`, `month` for `1y` and `all`. Weeks start on Monday. A bucket's key is its first day.
- Any other `range` or `bucket` is 400 "range must be 7d, 30d, 90d, 1y or all, and bucket day, week or month."

`Stats` (byte counts are integers; a field marked nullable is `null` when there is no data):
- `range`, `bucket`: the values in effect. `from`: the first day of the range, `null` for `all`. `to`: today. `since`: the first day with any recorded statistic, `null` when nothing is recorded.
- `totals`: `lifetimeBytes` (all time, ignores the range), `rangeBytes` (server bytes in range), `jobsCompleted`, `jobsFailed`, `successRate` (completed / (completed + failed), nullable), `avgSpeedBps` (downloaded bytes divided by download seconds of the jobs that finished in range, nullable), `articles` (articles the servers delivered in range), `missingArticles` (articles some server did not have, in range).
- `series[]`: one `{bucket, bytes, byServer[]}` per bucket from `from` (for `all`, from `since`) to `to`, oldest first, zero-filled; `byServer[]` is `{server, bytes}` by server name. Empty for `all` while nothing is recorded.
- `servers[]`: every server with usage in range, bytes descending: `{name, deleted, bytes, articles, missing, share}`. `share` is the server's part of `rangeBytes`, 0 when `rangeBytes` is 0. Usage is grouped by server id, not by name: a renamed server stays one entry under its current name, two servers with the same name are two entries, and a deleted server shows the last name it had (`deleted: true`). `byServer[].server` uses the same names.
- `indexers[]`: every indexer with activity in range, searches descending: `{name, deleted, searches, errors, avgLatencyMs, grabs, completed, failed}`. `avgLatencyMs` is null with zero searches. `grabs` counts the NZBs the indexer delivered for a search grab, booked on delivery before the NZB is queued. `completed` and `failed` count the finished jobs grabbed from that indexer, so `completed + failed` can be lower than `grabs` (a grab that could not be queued, a job still in the queue or deleted). Indexers are counted by name; `deleted` is true when no indexer has that name any more.
- `categories[]`: `{name, jobs, bytes}` for the jobs that finished in range, bytes descending; a job without a category counts as `Default`.
- `failures[]`: `{stage, jobs}`, the failed jobs in range by the stage they failed in (`downloading`, `verifying`, `repairing`, `extracting`, `cleaning`), count descending.
- `postproc`: `jobs` (finished in range), `repaired` (jobs that ran a repair), `repairRate` (nullable), `avgVerifySecs`, `avgRepairSecs`, `avgExtractSecs` (each the average over the jobs that ran the stage, nullable).

Where the numbers come from: bytes, articles and missing articles from the per-server daily usage the engine saves at its checkpoints (as `Server.usage`); jobs, categories, failures and post-processing from one record per finished job, written together with its history entry; searches, errors, latency and grabs from a daily count per indexer. A job that is retried and finishes again counts once, with its final outcome. The daemon remembers the indexer a search grab came from on the job (`jobs.indexer`, not part of `Job`), so an indexer's `completed` and `failed` follow its grabs. Statistics from before M13: finished jobs still in the history are counted (without their indexer), and server usage since M12; searches before M13 are not.

`DELETE /api/stats` clears every statistic: the finished-job records, the per-server daily usage and the per-indexer counts. `Server.usage` (today, month, total) therefore starts again at zero; a block account's `quotaUsedBytes` is not reset. History, jobs, servers and indexers are not touched.

There is no statistics event: the UI refetches the stats query when `history.added` arrives.

## SABnzbd API

`GET` and `POST` on `/api` itself (no further path) answer the part of the SABnzbd API that Sonarr, Radarr, Lidarr and Prowlarr call, so they can add Downstream as a "SABnzbd" download client. The full reference is [specs/sabnzbd.md](specs/sabnzbd.md); this section only lists how it differs from the rest of this file.

- **Auth:** only the `apikey` query (or form) parameter, compared with the SABnzbd key from `SabnzbdSettings`. Checking a key never creates the SABnzbd key: before it exists (it is created when Settings first shows it), every key is `API Key Incorrect`, so a probe does not count as a stored setting and does not close the first-run setup (see "Login"). The main API key, `X-Api-Key` and the session cookie do not work here, and the SABnzbd key works nowhere else. `mode=version` needs no key.
- **Errors:** always HTTP 200 with `{"status": false, "error": "<text>"}`, because Sonarr shows the body of a 200 but not of a 4xx. Texts: `API Key Required`, `API Key Incorrect` (exactly these, Sonarr matches them), `not implemented` for an unknown `mode` or `name`, `Unknown category tv. Create it in Downstream under Settings, Categories.`, and the NZB texts of `AddNzbResult.items[].error`. A body over 100 MiB is the same `The upload is too large.` but with HTTP 200 and `status: false`. A failure inside Downstream gives `Something went wrong in Downstream. The log has the details.`
- **Names and fields** follow SABnzbd (`nzo_id`, snake_case), not the camelCase of the REST API.
- **History:** deleting through this API archives the entry. It disappears from this API's history list, but `GET /api/history` still lists it, and it can be retried or deleted there as usual.
- **Request bodies:** a urlencoded form is read whole, up to 1 MiB (more is `The upload is too large.`), before its `apikey` field is checked. A multipart body is read part by part. Until the key is checked (in the query or an `apikey` field), a file part answers `API Key Required`, and text fields are kept up to 64 KiB in all (each field up to 4 KiB); more answers `API Key Required` too. So the field order of Python `requests` (`data=` fields, the key among them, then the file) works, and a request without the key buffers at most 64 KiB. The *arr apps send the key in the query, so they are not affected.
- **Logs:** the request log keeps only the path, so the key in the query string is never logged. A wrong key is logged at WARN, like a 401.
- The origin check applies as on every `/api` route; the *arr apps send neither `Origin` nor `Sec-Fetch-Site`, so they pass.

## Events: `GET /api/events` (SSE)

One long-lived stream per browser tab. The SSE event name is the `type`, `data` is JSON.

| Event | Data | When |
|---|---|---|
| `status` | `Status` | Once a second while anything is active, and on every change otherwise |
| `job.updated` | `Job` plus `seq` | Progress (at most once a second per job), state changes, reorder, category change, new job |
| `job.removed` | `{"id", "seq"}` | Job left the queue (finished, failed or deleted) |
| `queue.paused` | `{"paused", "seq"}` | Global pause or resume |
| `queue.changed` | `{"seq"}` | More than 32 jobs changed at once (a reorder, a category renamed or deleted); stands in for their `job.updated` events. The UI fetches the queue again |
| `history.added` | `HistoryItem` | A job finished or failed |
| `search.snapshot` | `SearchSnapshot` | An indexer of a running search answered, failed or timed out |

- Every state change of a job is saved before it is published (CLAUDE.md, job states).
- A finishing job sends `job.updated` with its last active state, then `job.removed`, then `history.added`. No `job.updated` carries `completed` or `failed`.
- The stream sends no initial dump; see the refetch rule below.
- `job.updated` carries the `Job` only. Files, stages and the log come from `GET /api/jobs/{id}`; when a `job.updated` changes a job's `state`, an open detail view fetches it again.
- `search.snapshot` goes to every open stream, not only to the tab that started the search; the UI ignores ids it does not show.
- A stream that falls 256 events behind is closed by the daemon; the browser reconnects and refetches as below. A single command sends at most 32 `job.updated` events, then one `queue.changed` instead, so a reorder of a large queue does not drop the streams.
- `seq` numbers the daemon's events: it starts at 1 when the daemon starts and grows by one with every event of any type, so a stream can see gaps (events of types without `seq`). Only the queue events (`job.updated`, `job.removed`, `queue.paused`, `queue.changed`) carry it. It starts again at 1 after a restart; a restart always ends the stream, and the UI forgets the highest `seq` it has seen whenever the stream (re)opens, before it refetches.
- A stream opened without `X-Api-Key` (session cookie, or login mode `off`) checks its auth again with every `: ping` (every 15 s) and ends when it no longer passes: the cookie expired, the login settings or the API key changed (which end every session), or the login was turned on. `DELETE /api/session` ends the streams opened with that cookie at once. The UI then calls `GET /api/session` and sees the 401. A stream opened with `X-Api-Key` is not checked again.
- The UI never polls. It tracks `connecting` until the stream first opens, `reconnecting` while the browser retries after a drop, and `offline` after about 10 seconds without a connection; the top bar shows each of the three as a state and nothing while connected, and `offline` also brings the offline banner and the run bar's last-seen state. Every time the stream (re)opens, the UI refetches what is on screen, because events sent before that are lost.

## Error texts

The web UI shows these strings as they are, so they are copied from the daemon. A route that is not listed answers the generic text for its status.

| Status | When | Text |
|---|---|---|
| 400 | Body is not JSON for the route | The request body is not valid JSON for this route. |
| 400 | Unknown category (queue, NZB, grab) | Unknown category "*name*". |
| 400 | Queue `DELETE` with `deleteFiles` other than true or false | deleteFiles must be true or false. |
| 400 | History `DELETE` with `deleteFiles` other than true or false | deleteFiles must be "true" or "false". |
| 400 | History `status` | status must be "completed" or "failed". |
| 400 | History `limit` outside 1–200 or not a whole number | limit must be a whole number from 1 to 200. |
| 400 | History retry `stage` | stage must be "download", "repair" or "extract". |
| 400 | Search with an empty query | Type something to search for. |
| 400 | Search `sort` | sort must be relevance, age, size or grabs. |
| 400 | Downloads settings with a missing field | Send speedLimit (a number of bytes per second or null) and cleanupAfterSuccess (true or false). |
| 400 | Downloads settings with a negative `speedLimit` | speedLimit must not be negative. |
| 400 | Paths with a missing field | Send incomplete and completed (absolute folder paths) and watch (an absolute folder path or null). |
| 400 | Path that is relative (the field is `incomplete`, `completed` or `watch`) | The incomplete folder must be an absolute path, like /data/incomplete. |
| 400 | Path with `..` | The completed folder must not contain "..". |
| 400 | Incomplete and completed equal | The incomplete and completed folders must be different. |
| 400 | Incomplete and completed nested | The incomplete and completed folders must not be inside each other. |
| 400 | Folder that cannot be written to, or created when missing | Downstream can't write to the completed folder /data/completed. (for a missing folder: "Downstream can't create the completed folder /data/completed.") |
| 400 | NZB upload without files | No NZB file in the upload. |
| 400 | NZB upload with a `paused` that is not true or false | paused must be true or false. |
| 400 | NZB by URL that is not http or https | url must be an http or https link. |
| 400 | Server `quotaBytes` negative | quotaBytes must not be negative. |
| 400 | Server `quotaUsedBytes` negative | quotaUsedBytes must not be negative. |
| 400 | Stats `range` or `bucket` | range must be 7d, 30d, 90d, 1y or all, and bucket day, week or month. |
| 400 | Category with an empty name | name must not be empty. |
| 400 | Category `folder` that is not a plain relative folder | folder must be a relative path inside the completed folder. |
| 400 | `POST /api/session` with neither or both kinds of credentials | Send a user name and password, or the API key. |
| 400 | Login `mode` | mode must be "password" or "off". |
| 400 | Login user name empty, too long or with control characters | The user name must be 1 to 64 characters. |
| 400 | Login password missing | Choose a password. |
| 400 | Login password too short or too long | The password must be 8 to 256 characters long. |
| 401 | No key, wrong key, or no valid cookie | missing or invalid API key |
| 401 | `POST /api/session` with a wrong key | That API key is not right. It is in the file api_key in Downstream's data folder, or api_key in config.yaml. |
| 401 | `POST /api/session` with a wrong user name or password | That user name or password is not right. |
| 403 | Write from another website | This request came from another website and was blocked. |
| 404 | `PATCH` or `DELETE` `/api/queue/{id}` | This job is no longer in the queue. |
| 404 | `GET /api/jobs/{id}` | This job is no longer in the queue or the history. |
| 404 | `DELETE` or retry `/api/history/{id}` | This item is no longer in the history. |
| 404 | Server `PUT`, `DELETE` or test | This server no longer exists. |
| 404 | Indexer `PUT`, `DELETE` or test | This indexer no longer exists. |
| 404 | Category `PUT` or `DELETE` | This category no longer exists. |
| 404 | Search by id, grab, or indexer retry after the search expired | This search has expired. Run it again. |
| 404 | Any other missing id | This no longer exists. Reload and try again. |
| 404 | Unknown route, with a valid key | There is no such API route. |
| 405 | Wrong method on a route | method not allowed (still the bare text, not yet a plain sentence) |
| 408 | `POST /api/session` or `POST /api/setup/login` body not in within 5 s | The request body did not arrive in time. Try again. |
| 409 | `PATCH /api/queue/{id}` with `paused: true` on a job that is cleaning or finishing | The job is no longer in the queue. |
| 409 | `DELETE /api/history/{id}` for a job still in the queue | The job is still in the queue. Remove it from the queue instead. |
| 409 | Retry from a stage the daemon does not offer | This job cannot be retried from that step. Only failed jobs can be retried, and not from a later step than the one that failed. |
| 409 | Retry download of a job with damaged articles | Downloading again cannot help: some articles of this job arrived damaged and would fail again. |
| 409 | Retry of a stored job that cannot be loaded | The stored job is damaged and cannot be retried. |
| 409 | Category name already in use | A category with this name already exists. |
| 409 | Delete the Default category | The Default category cannot be deleted. |
| 409 | Move the incomplete folder while jobs are queued | Finish or remove the jobs in the queue before you move the incomplete folder. |
| 409 | Search with no enabled indexer | Add an indexer in Settings to search. |
| 400 | `POST /api/setup/login` with mode `off` | The first-run setup needs a user name and password. You can switch the login off later in Settings. |
| 409 | `POST /api/setup/login` after setup | Setup is already done. Log in instead. |
| 409 | Other conflicts | This changed in the meantime. Reload and try again. |
| 413 | JSON body over 1 MiB | The request body is too large. |
| 413 | Upload over 100 MiB | The upload is too large. |
| 415 | `POST /api/nzb` with another content type | Send the NZB as multipart/form-data or a URL as JSON. |
| 429 | `POST /api/session` after 10 failed logins within a minute | Too many failed logins. Wait a minute and try again. |
| 500 | Anything unexpected (details in the log) | Something went wrong in Downstream. The log has the details. |
| 503 | Engine starting or stopping | Downstream is starting or stopping. Try again in a moment. |

Server test and warning texts for a rejected login get a hint when the server has a block (M12, see Settings): "The server rejected the username or password. If the block is used up, top it up and update the amount in Settings." (test) and "Blocknews rejected the login. Check the username and password. If the block is used up, top it up and update the amount in Settings." (`server-login-failed` warning).

The job texts for a job the engine paused are under Status (`job-paused`) and Queue (`pausedReason`).

## Decisions

- **Browser auth:** session cookie from a login with user name and password (or the API key as the fallback), stateless HMAC value, same-origin check on writes; the login can be switched off (M8). Reasons and the rejected options are in [ui-integration.md](ui-integration.md).
- **Retry stage:** the daemon sends `retryStages`, so the UI no longer maps `failedStage` to a stage, and a retry that cannot help is not offered.

- **SABnzbd API (M7):** served at `/api` so the *arr apps need no URL base; a separate key, because SABnzbd puts the key in the URL, where proxies log it; history delete archives instead of deleting; an unknown category is refused instead of falling back to Default. Details in [specs/sabnzbd.md](specs/sabnzbd.md).
- **NZB by URL:** `POST /api/nzb` with a URL fetches from any host the daemon can reach, internal ones included. That is deliberate: the route needs the API key, and the daemon belongs to the person who has it. The SABnzbd API's `addurl` does the same with the SABnzbd key (M7, accepted): someone who has that key can make the daemon probe internal URLs and see the HTTP status. The key is meant only for the owner's own apps; regenerate it when it may have leaked, for example through a proxy log. The daemon never forwards its own `X-Api-Key` upstream. Some indexers put their key in the path, so the path is not safe to log either: logs keep only scheme and host.

## Open points

- **Snapshot size:** every `search.snapshot` carries all results and facets. Fine for a few hundred results; if it gets heavy, send only changed indexers and fetch results separately.
- **Settings changes:** no event tells other open tabs that servers, indexers or categories changed. The UI refetches after its own writes. Add a `settings.changed` event if multi-tab sync matters.
- **Testing an edited server or indexer:** a test takes either a saved id or unsaved input without the secret. Editing a saved entry and testing before saving needs both: proposal `{ id, input }` meaning "use these fields, fall back to the stored secret".
- **Server order:** the UI renumbers priorities and sends one `PUT /api/servers/{id}` per changed server. A single `PUT /api/servers/order` would avoid half-applied reorders.
- **Status after a passing test:** a server created right after a passing test still starts as `untested`. The daemon could test on create, or keep the last test result for the same input.
- **par2 behaviour setting (decided in M3):** no setting. Recovery volumes are always held back and fetched as par2 asks; repair runs only when needed. A category with post-processing off still verifies and repairs, but does not extract or delete anything. `docs/ux-flows.md` no longer lists it: its Downloads section has only the speed limit and cleanup after success.
- **Path checks:** free space and writability are only known for saved paths. A check endpoint would give feedback while typing.
- **Large queues:** `GET /api/queue` returns every job. If 500+ jobs get slow, add paging then, not before.
