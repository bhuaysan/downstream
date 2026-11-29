# UI integration (M5)

How the D1 prototype is connected to the real daemon: browser auth, the contract fixes found when comparing `docs/api.md`, the Go DTOs and the UI types, and the task breakdown for M5. Written in M5 Phase A. The contract itself stays in [api.md](api.md); this file holds the reasons.

## Browser auth

### Constraints

- The API key lives in `<data-dir>/api_key` (generated, 64 hex characters) or comes from `api_key` / `DOWNSTREAM_API_KEY`. Every `/api` route except `GET /api/health` needs it.
- `EventSource` cannot set headers, so `GET /api/events` cannot send `X-Api-Key`.
- The key must never appear in a URL. Our request log drops the query string, but a reverse proxy in front of the daemon, the browser history and `Referer` headers do not.
- API clients such as Sonarr keep sending `X-Api-Key`. Nothing changes for them.
- The Vite dev server (`make dev`) proxies `/api` to the daemon; auth must work through it.

### Options

| | A. Key entered once, traded for a session cookie | B. Cookie set when the embedded UI is served | C. Key in `localStorage`, header on fetch, ticket for SSE |
|---|---|---|---|
| How | Login screen posts the key to `POST /api/session`; the daemon answers with an HttpOnly, SameSite=Strict cookie. The middleware accepts the cookie or `X-Api-Key`. | `GET /` (index.html) sets the cookie for whoever loads the page. | The UI keeps the key in `localStorage` and sends `X-Api-Key`. For SSE it fetches a one-time ticket and opens `/api/events?ticket=…`. |
| Who gets in | Only someone who knows the key | **Anyone who can reach the port**: the key no longer protects the API from a browser | Only someone who knows the key |
| XSS impact | Script can call the API while the page is open, but cannot read the cookie or the key | Same as A, but moot given the row above | Script can read the key and use it from anywhere, for ever |
| CSRF | Cookie is ambient: needs SameSite=Strict plus an origin check (below) | Same as A | None (header auth) |
| Secret in a URL | Never | Never | The SSE ticket is (short-lived, single use, but a proxy logs it) |
| Restart | Stateless cookie survives it | Survives | Survives |
| Work | Login endpoint, cookie check in the middleware, a login screen | Smallest | Ticket store, a second auth path for one route, key storage in the UI |

B is out: it turns "has the key" into "can reach the port". C works but keeps the long-lived key where any script on the page can read it, and still puts a secret into a URL. **A is chosen.**

### Decision: session cookie from a login (option A)

**Login.** When the UI gets a 401, it shows a login screen: one field, "API key", with the hint where to find it ("the file `api_key` in Downstream's data folder, or `api_key` in `config.yaml`"). The UI posts `{"apiKey"}` to `POST /api/session`. A matching key (constant-time compare) gets `204` and the cookie; a wrong one `401`. The UI never stores the key; the field is cleared after the request.

**Cookie.** `downstream_session`, `Path=/api`, `HttpOnly`, `SameSite=Strict`, `Max-Age` 30 days, `Secure` when the request came in over TLS. The value is stateless:

```
v1.<issued unix seconds>.<base64url(HMAC-SHA256(key = API key, msg = "downstream session v1|" + issued))>
```

- The MAC is base64url **without padding** (Go's `base64.RawURLEncoding`): 43 characters for SHA-256, no `=`. A value with padding is invalid.
- Valid when the MAC matches (constant-time) and `issued` is at most 30 days old and at most one minute in the future.
- Stateless means no session table and no migration, and a daemon restart does not log the browser out.
- The cookie does not contain the key, only a MAC keyed by it. Changing the API key ends every session at once; that is also the "log out everywhere" switch.
- `DELETE /api/session` clears the cookie in this browser. The value stays valid until it expires; that is acceptable because it is HttpOnly and only this browser had it.
- The lifetime is not extended by use. After 30 days the UI shows the login screen again.

**Middleware.** `requireAPIKey` becomes `requireAuth`:
1. If `X-Api-Key` is present, it decides alone: match → through, otherwise 401. (A wrong header never falls back to a cookie.)
2. Otherwise a valid `downstream_session` cookie → through.
3. Otherwise 401 `{"error": "missing or invalid API key"}`, logged at WARN as today.

**CSRF.** The cookie is sent automatically, so cookie-authenticated writes need protection:
- `SameSite=Strict` stops other sites from sending it. It does not stop *same-site* origins, and same-site ignores the port: Sonarr's web UI on `http://host:8989` is same-site with Downstream on `http://host:8080`.
- So the `/api` router is wrapped in Go's `http.CrossOriginProtection` (standard library since Go 1.25, no new dependency). It rejects non-safe methods (POST, PUT, PATCH, DELETE) whose `Sec-Fetch-Site` is not `same-origin`/`none`, or, for older browsers, whose `Origin` host does not match `Host`. Requests without either header (curl, Sonarr, Go clients) pass, so header clients are not affected. A rejection is `403 {"error": "..."}` (its deny handler is set to our JSON error).
- GET routes have no side effects, and we send no CORS headers, so another origin cannot read their answers.
- The same wrapper covers `POST /api/session`, so a cross-origin page cannot even try keys.

**SSE.** `EventSource('/api/events')` is same-origin and sends the cookie on its own. No token, no query string. When the stream fails, `EventSource` cannot tell 401 from "daemon down". So when it reaches `CLOSED` (a non-200 answer) the UI calls `GET /api/session`: 401 → login screen and no more reconnects; a network error → keep the `reconnecting`/`offline` cycle. A 401 on any fetch also leads to the login screen.

**Vite dev proxy.** The browser talks to `http://localhost:5173`; the cookie is host-only for that origin with `Path=/api`, and the proxy forwards it. The proxy must keep the original `Host` (Vite's default, `changeOrigin: false`), so the origin check sees `Origin: http://localhost:5173` and `Host: localhost:5173`. `Sec-Fetch-Site` is `same-origin` anyway. Nothing to change in `vite.config.ts`.

**Behind a reverse proxy with TLS.** The daemon sees plain HTTP. Without more setup the cookie lacks `Secure`; it still works, because the browser only talks HTTPS to the proxy. Since M10 the startup setting `trusted_proxies` lists the proxies' addresses: for a request whose TCP peer is in that list, `X-Forwarded-Proto: https` makes the cookie `Secure`. No other forwarded header is read, and from any other peer the header is ignored (rule in [api.md](api.md), "Session"). `http.CrossOriginProtection` compares `Origin` with `Host`, so the proxy must pass the original `Host` (the nginx/Caddy default for `proxy_pass` with `$host` / Caddy's `reverse_proxy`). M6 documents this.

**Brute force.** The generated key has 256 bits; guessing is not practical. A user-chosen key has at least 16 characters. Failed logins are 401 and logged at WARN like every 401, which makes guessing visible. No rate limit in M5 (M8 adds one, below).

**Never logged:** the key, the cookie value, the login body. The request log already logs only method, path and status.

### M8: user name and password (2026-11-28)

The owner asked for a user name and password login, as SABnzbd, Sonarr and Radarr have, that can also be switched off. Option A stays; only what is traded for the cookie changes. The contract is in [api.md](api.md) "Login".

- **Login modes**, stored in the SQLite settings table (key `login`): `password` (a user name and a PBKDF2-SHA256 hash, 600 000 iterations, 16-byte salt, from the standard library's `crypto/pbkdf2`) or `off`. Without the key the mode is `setup` on an empty install and `apikey` otherwise (an install from before M8); "empty" is defined in api.md "Login".
- **API key as fallback.** `POST /api/session` still takes the API key in every mode. Whoever can read `api_key` can get in and set a new password, so there is no reset command.
- **First run is open.** In mode `setup`, `POST /api/setup/login` needs no auth, as the first setup in Sonarr and Jellyfin. The window closes once a login is saved, or once the install is not empty (a server, indexer, job, search, extra category or stored setting exists). An old install updated to M8 has at least a stored setting or a search once it was used, and deleting its servers, indexers and history does not reopen it. The check runs again inside the transaction that saves the login, and before any password is hashed, so a closed setup costs no CPU. The risk is that someone who reaches the port first takes over a fresh install; it is accepted because no data and no accounts exist yet.
- **Login off** lets every request without `X-Api-Key` through. `http.CrossOriginProtection` stays in front, so other websites still cannot write, and they cannot read answers without CORS headers. DNS rebinding could reach an install with login off; the Settings warning says that only trusted networks should reach it.
- **Cookie v2.** `v2.<issued>.<base64url(HMAC-SHA256(key = session secret + API key, msg = "downstream session v2|" + issued))>`. The session secret is 32 random bytes as hex in the settings table (key `session_secret`). It is replaced on every login change, which ends every other session; the browser that made the change gets a fresh cookie. Changing the API key also ends every session, as before. v1 cookies are no longer valid.
- **Brute force.** Passwords are weaker than the generated key, so failed logins are now limited: 10 within a minute for the whole daemon, then 429. It is counted globally because behind a reverse proxy every request has the same address. A guesser can lock the owner out for a minute at most, and the API key login uses the same limit. A login takes a slot before its check runs and gives it back on success, so parallel requests cannot get past the limit.
- **Never logged:** password, hash, session secret, cookie value and the login body.

### Routes

| Method | Path | Auth | Body | Response |
|---|---|---|---|---|
| POST | `/api/session` | none (origin check applies) | `{"apiKey"}` | 204 + `Set-Cookie`; 401 wrong key; 400 bad JSON |
| GET | `/api/session` | cookie or header | | 204; 401 |
| DELETE | `/api/session` | none | | 204, clears the cookie |

Built in T1: the handlers are in `internal/api/session.go`, the routes in `internal/api/api.go`. UI: `ApiClient.session()`, `login()`, `logout()` in `web/src/api/`.

## Contract gaps

Found by comparing `docs/api.md`, `internal/api` (DTOs, handlers) and `web/src/api` (types, real client, mock) in Phase A. "Wrong side" is the side that changes. The items that `api.md` marked *(M5)* during Phase A are these; the markers are gone now. Phase A already changed `api.md`, `types.ts`, `ApiClient`, the real client and the mock so they compile against the new shapes; the daemon does not send the new fields yet.

### Contract changes (new or changed fields)

| # | Gap | Wrong side | Fix | Task |
|---|---|---|---|---|
| C1 | No browser auth: the UI sends no key, `EventSource` cannot | both | Session cookie (above); `ApiClient.session/login/logout` | T1, T4 |
| C2 | `publishedAt` of a result or source without a date is sent as `0001-01-01T00:00:00Z` (`convert.go` `formatTime`) | contract | Nullable in `api.md`, `types.ts` (done); DTO `*string` via `timePtr`; UI shows "–"; age sort puts them last (Go's `rank.go` already does for a zero time) | T3 |
| C3 | Engine pauses a job itself when its files change on disk; only the job log says so | contract | `Job.pausedReason` and warning kind `job-paused` (`subjectId` = job id) | T3, T5 |
| C4 | "Retry download" offered for a job that failed on damaged articles; it fails again (`RequeueJob` clears only missing bits) | UI and contract | `retryStages` on `HistoryItem` and `JobDetail`, computed by the daemon; `download` left out when the job has damaged segments and failed before extracting; a retry outside the list is 409. Replaces `retryStageFor` in the UI and closes the old "Retry stage" open point | T3, T6 |
| C5 | `GET/PUT /api/settings/paths` are documented and called by the UI but do not exist in the daemon (the store has `Paths`/`SetPaths`; the engine reads the paths once at start) | Go | Routes stubbed in Phase A (`internal/api/paths.go`, 501); handlers plus an engine method that applies `completed` and `watch` at once and `incomplete` only with an empty queue (409 otherwise) | T2, T8 |

### Go is wrong (no contract change)

| # | Gap | Fix | Task |
|---|---|---|---|
| G1 | `jobsActive` counts `queued` jobs (`engine/report.go statusLocked`) | count `downloading`…`cleaning` only | T3 |
| G2 | `queueLeftBytes` leaves out paused jobs | include them | T3 |
| G3 | `currentStage` is the top job's state even when it is `queued` or `paused` | first job in an active state, else null | T3 |
| G4 | 404 bodies are a bare "not found" (`errors.go fail`) for jobs, servers, indexers, categories; 500 is "internal error"; 409 fallback is generic | plain messages per resource as in `api.md` Conventions (history and search already do this) | T3 |
| G5 | `StageTiming.durationSeconds` is null for a finished stage of 0 s (`convert.go`, `Duration > 0`) | null only while the stage runs | T3 |
| G6 | Testing a saved server while the engine downloads from it opens the full configured count on top (ROADMAP M5) | keep the stored status on `too-many-connections` and say in the message that the engine holds connections (smallest fix; counting the engine's connections needs engine changes) | T10 |

### UI or mock is wrong

| # | Gap | Fix | Task |
|---|---|---|---|
| U1 | `queryText.ts` accepts `s\d{1,2}e\d{1,3}`; `docs/search-syntax.md` says 1–4 digits each | follow the doc | T7 |
| U2 | Mock query problem messages (`mock/searchQuery.ts`) are invented | use the fixed texts from `search-syntax.md` | T9 |
| U3 | "Try another source" action (only left in `DesignPage.tsx`); grab falls back on its own | drop it | T7 |
| U4 | Grab errors: the UI must handle 400 (unknown category), 404 (expired), 502 (all sources failed), 503 | show the message as is; 404 offers "Run it again" | T7 |
| U5 | Mock texts differ from Go: server/indexer test messages (Go pluralizes, "only 6 of 8", `tls`, `too-many-connections`, `not-newznab`), 404 texts, Default-category text, `job-paused`/warning texts, NZB item errors and names, grab 404 text | copy Go's texts into the mock | T9 |
| U6 | Mock accepts what Go rejects: empty search query, search with no indexer (409), unknown category on PATCH/NZB/grab (400), server/indexer/category validation (400/409), `apikey=` left in an indexer URL, delete of an unknown server/indexer (404), PATCH pause of a cleaning job (409), history `limit` > 200 | mirror Go's checks | T9 |
| U7 | Mock bumps a search's `revision` on every read (`searchRuns.ts snapshotOf`); a GET can then beat a newer event snapshot | bump only on change | T9 |
| U8 | Mock `retryJob` sets `source: 'search'`; Go keeps the source | keep it | T9 |
| U9 | Mock offline is `ApiError(0, …)`; the real client throws a `TypeError` from `fetch` | the real client maps network errors to `ApiError(0, "Can't reach Downstream.")` so screens handle one case | T4 |
| U10 | The UI never sees 401 handling: any 401 must lead to the login screen; the SSE reopen loop must stop on 401 | `ApiError` 401 → auth state; `sse.ts` probes `session()` on `CLOSED` | T4 |
| U11 | `job.updated` for a job that already reached `completed`/`failed` is upserted into the queue (`cache.ts`) | drop finished states from the queue cache; check the engine's event order in T11 (verified in T11: the engine sends `job.updated` with the last active state, then `job.removed`, then `history.added`, never a finished state on `job.updated`) | T4 |
| U12 | `docs/ux-flows.md` still lists the par2 setting under Downloads; it has no login screen | drop the line; add the login screen | T4 |

### Documentation only (done in `api.md` in Phase A)

201 for creates; 403/405/413/415; `PATCH /api/queue/{id}` 409 and 400; `deleteFiles` values; NZB item error texts, 400/413/415 for `/api/nzb`; history `limit` 1–200 (default 50), case-insensitive `category`, 400 for bad parameters; search 400/409 texts, retry-indexer 404, saved searches always `[]`; settings validation and download-settings 400/503; `speedHistory` shorter during the first minute; `search.snapshot` goes to every stream; a stream 256 events behind is closed. The grab codes 404/503/500 were already in `api.md`.

Checked and fine: job `state`/`source` values, `JobFile.kind`, facet keys, tool names (`par2`, `unrar`, `7z`), every slice encodes as `[]`, `ServerTestResult.connections` null unless OK.

## Task breakdown

Every task runs in its own worktree from `feat/m5-ui`. "Owns" lists the files only that task may change; nothing else may touch them while it runs. **Frozen during the parallel phase** (changes go to the orchestrator, who edits them between merges): `docs/api.md`, `web/src/api/types.ts`, `web/src/api/ApiClient.ts`, `web/src/api/realClient.ts`, `internal/api/api.go` (except T1), `internal/api/dto.go` and `convert.go` (except T3), `cmd/downstream/main.go`, `go.mod`, store migrations, `ROADMAP.md`. The *(M5)* markers in `api.md` were removed in T13, after the merges.

Go tasks follow the test-first flow (`test-writer`, then `go-implementer`); new tests go in new `*_test.go` files so `helpers_test.go` stays untouched (a task that needs a helper adds it to its own test file).

| Task | What | Owns | Needs | Model |
|---|---|---|---|---|
| **T1** Auth backend | `requireAuth` (header or cookie), session cookie value, `POST/GET/DELETE /api/session`, `http.CrossOriginProtection` around `/api` with a JSON 403, tests for all of it (cookie on `/api/events`, wrong header with a good cookie, cross-origin POST, header client without `Origin`) | `internal/api/api.go`, `internal/api/session.go`, `internal/api/session_test.go` (new), `internal/api/auth_test.go` | – | Opus (security) |
| **T2** Paths API | `GET/PUT /api/settings/paths`, free space and writability, engine method to apply new paths (incomplete only with an empty queue), restart of the watch folder | `internal/api/paths.go`, `internal/api/paths_test.go` (new), `internal/engine/engine.go`, `internal/engine/watch.go`, a new `internal/engine/paths.go` and its test | – | Opus (engine concurrency) |
| **T3** Contract fixes in the daemon | C2, C3, C4 (Go side), G1–G5: nullable `publishedAt`, `pausedReason` and `job-paused`, `retryStages` with 409, status counts, plain 404/500 texts, stage duration | `internal/api/dto.go`, `convert.go`, `errors.go`, `history.go`, `queue.go`, `categories.go`, `indexers.go`, `search.go`, `servers.go` (404 texts only), `internal/engine/report.go`, `views.go`, `jobs.go`, `post.go`, `commands.go`; new test files | – | Opus (engine; retry semantics) |
| **T4** Real client, auth UI, SSE | Login screen and auth state, 401 handling, network errors as `ApiError(0)`, SSE `session()` probe and reconnect after a daemon restart, finished jobs out of the queue cache, `ux-flows.md` login screen and par2 line | `web/src/api/client.ts`, `sse.ts`, `cache.ts`, `useServerEvents.ts`, `useConnection.ts`, `queries.ts`, `mutations.ts`, `settingsMutations.ts`, `ApiProvider.tsx`, `apiContext.ts`, `web/src/main.tsx`, `web/src/router.tsx`, `web/src/pages/LoginPage.tsx` (new), `web/src/components/AppShell.tsx`, `OfflineBanner.tsx`, `docs/ux-flows.md` | – (T1 for the browser check) | Opus (auth, SSE reconnect) |
| **T5** Queue and status bar | Queue page, status line and sparkline against real data; `pausedReason` and `job-paused` banner; add-NZB dialog errors; large-queue states (500+ jobs) | `web/src/pages/queue/`, `QueuePage.tsx`, `components/StatusLine.tsx`, `SpeedSparkline.tsx`, `AddNzb*.tsx`, `addNzbContext.ts`, `DropOverlay.tsx`, `DeleteJobsDialog.tsx`, `useQueuePause.ts` | – | Sonnet |
| **T6** History and job detail | History page and detail drawer against real data; retry buttons from `retryStages` (delete `retryStageFor`); long-running post-processing states | `web/src/pages/history/`, `HistoryPage.tsx`, `components/JobDetailDrawer.tsx`, `components/jobDetail/`, `useJobActions.ts`, `useNewFailures.ts` | – | Sonnet |
| **T7** Search | U1, U3, U4; slow and failing indexers; problems from the real parser | `web/src/pages/search/`, `web/src/pages/DesignPage.tsx` | – | Sonnet |
| **T8** Settings and onboarding | Servers, indexers, categories, paths, downloads, tools (`GET /api/tools` shown under Settings), onboarding, against real data and real error texts | `web/src/pages/settings/`, `SettingsPage.tsx`, `web/src/pages/onboarding/`, `OnboardingPage.tsx` | – (T2 for the browser check of paths) | Sonnet |
| **T9** Mock alignment | U2, U5–U8: the mock answers like the daemon | `web/src/api/mock/` | – | Sonnet |
| **T10** Server test while downloading | G6 | `internal/api/servers.go`, `internal/api/servers_connection_test.go` | T3 (shares `servers.go`) | Sonnet |
| **T11** Integration check | Every screen against a running daemon with a real server and indexer, desktop and phone width, light and dark, `DESIGN.md`; slow indexers, real NNTP errors, a 500-job queue, long post-processing; event order of finished jobs (U11) | fixes go back to the owning task's files, one at a time | all | Opus (debugging, browser) |

**Status:** T1–T10, T12 and T13 are merged. T11 (integration check) is next.

**Order.** T1, T2, T3, T4, T5, T6, T7, T8 and T9 can run at the same time; their files do not overlap. T10 after T3. T11 last. If fewer sessions are wanted: T1+T4 (auth end to end) first, then the backend fixes T2/T3, then the pages.

**Drag to reorder** (queue and servers) and **changing the category of several jobs** from the D1 deferred list are not in these tasks; see the open points.

## Open points for the orchestrator

1. **Session lifetime:** 30 days, fixed. Alternatives: sliding renewal, or "until the browser closes" (no `Max-Age`).
2. **`Secure` behind a TLS proxy:** resolved in M10 with the `trusted_proxies` setting (see "Behind a reverse proxy with TLS").
3. **Changing `incomplete` with jobs in the queue:** proposed 409. Moving the job folders is possible but is engine work with crash cases.
4. **Large queues:** a virtualised list for 500+ jobs (D1 deferred) without a new dependency means a hand-written windowing component. Decide in T5 whether the plain list is fast enough first.
5. **D1 deferred items** (drag to reorder, bulk category change, tablet rail): build in M5 or move to "Later"?
6. **Damaged-article retry:** the proposal hides "Retry download". The alternative from the ROADMAP, tracking damaged bits per segment so a download retry refetches them, is engine work with a migration and is not proposed.
