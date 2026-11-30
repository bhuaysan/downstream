# Indexers and search (M4)

Design of `internal/indexer` (Newznab client) and `internal/search` (query, release names, fan-out, dedupe, ranking, facets, grab). The query language is in [search-syntax.md](search-syntax.md), the HTTP/SSE contract in [api.md](api.md) (Search, Settings, Events), the protocol in [specs/newznab.md](specs/newznab.md).

Scope is what M4 needs. Not in M4: paging past the first result page, RSS, saving searches from the UI, a per-indexer timeout setting, diacritic folding.

## Packages and dependencies

```
api ──> search ──> indexer
  │        └─────> store
  ├──> engine
  └──> store
```

- `indexer` knows HTTP and Newznab XML only. From Downstream it imports only `nzb` (for `nzb.MaxSize`).
- `search` imports `indexer` and `store`, never `engine` or `api`. It does not queue jobs: `Grab` returns the NZB bytes and the API handler hands them to `engine.AddNZB`.
- `api` owns the HTTP handlers and merges the search snapshots into `/api/events`.

## `indexer`: Newznab client

One `Client` per configured indexer, built from `indexer.Config{URL, APIKey, HTTPClient}`. It is cheap and stateless; `search` builds one per request from the stored indexer. Every method takes a context; the caller sets the deadline.

**URL.** The stored URL is the API endpoint without the key. `New` accepts `http`/`https` with a host, removes trailing slashes from the path and appends `/api` when the path does not then end in `/api` (`https://indexer.example` and `https://indexer.example/api` are the same; `https://host/api/v1/api` stays as is). A URL with an `apikey` query parameter is rejected by `New` (`ErrInvalidURL`); the API handler strips it before (see "API handlers").

**Requests.** `GET <url>?t=<fn>&apikey=<key>&...` with `User-Agent: Downstream`, never with Downstream's own `X-Api-Key`.
- `Caps(ctx)`: `t=caps`. Returns `Caps` (limits, the three search types with `available` and the `supportedParams` set, the category tree).
- `Search(ctx, Request)`: `t=search|tvsearch|movie` with `q`, `cat`, `season`, `ep`, `imdbid`, `maxage`, `limit`, and always `extended=1`. Empty fields are not sent. The client does not check caps; `search.Plan` does.
- `FetchNZB(ctx, Item)`: fetches `Item.NZBURL`; when that is empty, `t=get&id=<guid>` on the API URL.

**Responses.** Bodies are capped (caps and search 10 MiB, NZB `nzb.MaxSize`); a larger body is an error, not a truncated parse. XML only (`encoding/xml`); `UTF-8` and `ISO-8859-1`/`latin1` (decoded by hand, no new dependency). Any other declared charset is `ErrNotNewznab`.
- An `<error code= description=>` root is an `*APIError`, whatever the HTTP status.
- HTTP 401/403/429 → `*APIError` with `HTTPStatus` set (and `Code` 0), so a 429 keeps its `Retry-After`; it matches `ErrKeyRejected` (401/403) or `ErrRateLimited` (429). An `<error>` body that comes with HTTP 429 keeps its code and also sets `HTTPStatus` 429, so it matches `ErrRateLimited` whatever the code is. Any other non-2xx → `ErrUnreachable`. A transport error is wrapped with `ErrUnreachable`; a cancelled or expired context is returned as the context error (wrapped), so the caller can tell its own timeout apart with `ctx.Err()` (ROADMAP M2 lesson).
- A 2xx body that is neither the expected root (`caps`, `rss`) nor `error` (an HTML login page, JSON) is `ErrNotNewznab`.
- `FetchNZB`: an `<error>` body is an `*APIError` (300 → `ErrNoSuchItem`); HTML (`Content-Type: text/html` or an `<html`/`<!doctype html` start, like `internal/api/nzb.go`) or a body whose root is not `nzb` is `ErrNotNZB`. The NZB itself is parsed later by the engine.

**Items.** Parsed per `specs/newznab.md` "Search response": title, guid, NZB URL (`enclosure url`, then `link`), size (`newznab:attr size`, then `enclosure length`), post date (`usenetdate`, then `pubDate`; RFC 1123/1123Z/822/822Z/2822 layouts, numeric and named zones), categories (every `category` attr, deduplicated), grabs (`-1` when absent), `password` attr (`1` or `true` → `Password`), `imdb` attr (digits). `DetailsURL` is `comments`, else the guid when `isPermaLink` is true; it is dropped (empty) unless it is `http`/`https` and does not contain the API key. Items without a title or without any NZB URL and guid are skipped. Titles are trimmed and cut to 512 bytes; control characters are removed.

**Errors.** `APIError{Code, Description, RetryAfter}`: `Description` is the indexer's text with control characters removed, cut to 200 bytes; `RetryAfter` comes from a `Retry-After` header (seconds or HTTP date) when present. `errors.Is` maps codes to sentinels:

| Code | Sentinel | `Indexer.status` |
|---|---|---|
| success | – | `ok` |
| 100, 101, 102, 910; HTTP 401/403 | `ErrKeyRejected` | `key-rejected` |
| 500, 501 (de-facto); HTTP 429 | `ErrRateLimited` | unchanged |
| 300 | `ErrNoSuchItem` | unchanged |
| network error, other non-2xx | `ErrUnreachable` | `unreachable` |
| not Newznab XML | `ErrNotNewznab` | `unreachable` |
| other codes (200–203, 900, …) | none (plain `*APIError`) | unchanged |
| our own timeout | (context error) | `unreachable` |
| service shutdown (service context cancelled) | (context error) | unchanged, not reported |

**Key redaction.** No error string and no log line contains the API key. `url.Error` quotes the full URL, so the client unwraps it and wraps only its cause (same as `internal/api/nzb.go`). Indexers sometimes echo the key, so the client replaces every occurrence of the key in `APIError.Description` and in item titles with `[redacted]`. `Item.NZBURL` carries the key and is tagged `json:"-"`; it is never logged or put into a DTO. Redirects: the client uses a copy of the configured `http.Client` whose `CheckRedirect` deletes the `Referer` header (Go would otherwise send the previous URL, query and key included, to the redirect target) and stops after 10 redirects. The client does not log; callers log the indexer id and name. Tests assert that the key appears in no returned error for every failure path.

## `search`: the pieces

The package is split so that the parts can be built in parallel; each file has one owner (see ROADMAP M4 task list):

| File | Contents |
|---|---|
| `doc.go`, `types.go` | Package doc, `errNotImplemented` and sentinels (`doc.go`); shared types `Result`, `Source`, `Snapshot`, `Facet`, … (`types.go`) |
| `query.go` | `Parse(raw, Env) Query` — the grammar of search-syntax.md |
| `release.go` | `ParseRelease(title) ReleaseInfo` — release names |
| `plan.go` | `Plan(Query, indexer.Caps)` (Newznab request per indexer), `SuggestCategory` |
| `filter.go` | `Match(Query, Result, now)` — the local filter |
| `dedupe.go` | `Dedupe([]Hit) []Result` |
| `rank.go` | `Score`, `SortResults`, `OrderSources` |
| `facets.go` | `Facets([]Result, now)` |
| `service.go`, `errors.go` | `Service`: fan-out, result cache, snapshots, retry, grab, caps cache, SSE fan-out; plain error texts |

### Release-name parser (`release.go`)

`ParseRelease` reads scene-style names (`The.Expanse.S02E05.1080p.WEB-DL.DDP5.1.H.264-NTb`). It never fails; unknown parts stay empty.

1. Trim surrounding whitespace, then strip a trailing `.nzb` (any case) and a trailing bracketed tag (`[rartv]`, `[eztv]`), then trim again. The bracket is kept when its content, split like rule 3, holds a tag of rule 7 (resolution, source, codec, HDR, audio) or a year (four digits, `1900`…`2099`): `Show.S01E01.[1080p]` keeps `1080p`, `Movie.2019.1080p-GRP[rarbg]` loses `[rarbg]`.
2. **Group:** the text after the last `-`, when it is 1–30 characters of letters, digits and `_` (no dot, no space) and not part of a known multi-token value (`WEB-DL`, `DTS-HD`, `DTS-X`, `MPEG-2`, `VC-1`, `Blu-Ray`): the token before the `-` joined with the candidate by `-` is not one of the multi-token spellings in rule 7 (case-insensitive). Known limitation: `S01E02-E03` at the very end reads `E03` as the group. `Some.Movie.2019.1080p.BluRay.x264-SPARKS` → `SPARKS`; `WEB-DL` at the end is not a group. The group (and its `-`) is removed before tokenizing. A name without `-` has no group. Known limitation: a bare `X-Men` reads `Men` as the group.
3. Split the rest at `.`, `_`, ` `, `-`, `(`, `)`, `[`, `]`, `{` and `}` into tokens (empty tokens dropped), keeping the original text of each. Matching is case-insensitive. A `+` stays in its token (`HDR10+`, `DD+`).
4. **Season/episode:** a whole token `S<1–3 digits>` optionally followed by one or more `E<1–4 digits>` (`S01E02`, `S01E02E03`; `S01E02-E03` tokenizes to `S01E02`, `E03`), or `<1–2 digits>x<2–3 digits>` (`1x02`; `1920x1080` is not one). The episode is the first one; `S01` alone is a season pack (episode -1). The first matching token wins; a token at index 0 counts too (`S01E01.Pilot`).
5. **Year:** a token of exactly four digits `1900`…`2099` that is not the first token. Candidates are the tokens before the first season/episode token or the first resolution token at index ≥ 1 (whichever comes first; all tokens when neither exists); the last candidate wins. Source tokens do not end the candidates, because `web` is also an ordinary word (`Charlottes.Web.2006.1080p` → 2006). `2001.A.Space.Odyssey.1968.1080p` → 1968; `1917.1080p.BluRay` → unset; `1917.2019.1080p` → 2019; `Blade.Runner.2049.2017.1080p` → 2017. Known limitation: `Blade.Runner.2049.1080p` reads 2049. A daily show (`Show.2024.03.15.720p`) gets the year and no season/episode; `ReleaseInfo` has no date.
6. **The title end** `m` is the smallest index of: the season/episode token, the year token, the first resolution token at index ≥ 1. When none of these exists, `m` is the index of the first source token at index ≥ 1; when that does not exist either, there is no marker (`m` = number of tokens).
7. **Resolution, source, codec, HDR, audio** are read only from tokens at index ≥ `m`, or from index ≥ 1 when there is no marker, so title words (`Opus.2025.1080p`, `The.Web.S01E01`) are not read as tags. Token tables: every spelling search-syntax.md accepts for the operator (after `opnorm`) plus the spellings below, mapped to the same canonical values. Multi-token spellings are matched over neighbouring tokens and consume them: `H.264` (`H`,`264`), `MPEG-2`, `VC-1`, `DDP5.1`, `DTS-HD.MA` (one value `DTS-HD MA`, not also `DTS`), `DTS-HD` → `DTS-HD MA`, `DTS-X`/`DTSX` → `DTS:X`, `WEB-DL`, `Blu-Ray`, `HDR10+`, `DoVi`, `Dolby.Vision` → `DV`. An audio token may carry a glued channel digit (`DDP5`, `DD5`, `AAC2`, `DD+7`, `TrueHD7`); `MP3`, `AC3` and `EAC3` are names, not channel counts. `2160p`/`4K`/`UHD` → `2160p`; `1080i` → `1080p`. Bare numbers (`1080`, `5.1`, `7.1`) and other tags (`10bit`, `PROPER`, `AMZN`) are ignored. Resolution, source and codec: the first match wins, except that `Remux` (also `BDRemux`) wins over any other source. HDR and audio collect every match in name order without duplicates (`DV.HDR10` → `DV`, `HDR10`; `TrueHD.Atmos` → `TrueHD`, `Atmos`).
8. **Title words:** the tokens before `m` (all tokens when there is no marker), each normalized like a query word (search-syntax.md, "Tokenization": lowercased, split at every non-letter/digit, empty parts dropped), used by ranking. `Charlotte's.Web.2006` → `charlottes`, `web` (the apostrophe inside a word is removed, not split). `HDR` and `Audio` are nil when nothing was found; `TitleWords` is nil when there are no tokens.

`ReleaseInfo` → `docs/api.md` JSON: `hdr` and `audio` are joined with a space (`"DV HDR10"`), unset fields are `null`.

Example rows for the table test:

| Name | res | source | codec | hdr | audio | group | S | E | year |
|---|---|---|---|---|---|---|---|---|---|
| `The.Expanse.S02E05.1080p.WEB-DL.DDP5.1.H.264-NTb` | 1080p | WEB-DL | H.264 | | EAC3 | NTb | 2 | 5 | |
| `The.Expanse.S02.1080p.BluRay.x264-ROVERS` | 1080p | BluRay | H.264 | | | ROVERS | 2 | | |
| `Dune.Part.Two.2024.2160p.UHD.BluRay.REMUX.DV.HDR10.HEVC.TrueHD.Atmos.7.1-FGT` | 2160p | Remux | H.265 | DV HDR10 | TrueHD Atmos | FGT | | | 2024 |
| `Blade.Runner.2049.2017.1080p.BluRay.x265.10bit.DTS-HD.MA.5.1-SWTYBLZ` | 1080p | BluRay | H.265 | | DTS-HD MA | SWTYBLZ | | | 2017 |
| `2001.A.Space.Odyssey.1968.1080p.BluRay.x264-AMIABLE` | 1080p | BluRay | H.264 | | | AMIABLE | | | 1968 |
| `1917.1080p.BluRay.x264-SPARKS` | 1080p | BluRay | H.264 | | | SPARKS | | | |
| `Slow Horses S03E01 720p HDTV x264-SYNCOPY` | 720p | HDTV | H.264 | | | SYNCOPY | 3 | 1 | |
| `Severance.S01E09.HDR.2160p.WEB.H265-GGEZ[rartv]` | 2160p | WEB-DL | H.265 | HDR | | GGEZ | 1 | 9 | |
| `show_name_1x02_dvdrip_xvid` | | DVDRip | XviD | | | | 1 | 2 | |
| `Some.Movie.2019.WEB-DL` | | WEB-DL | | | | | | | 2019 |
| `Concert.2023.FLAC-GRP` | | | | | FLAC | GRP | | | 2023 |
| `random words` | | | | | | | | | |

### Planning a request per indexer (`plan.go`)

`Plan(q, caps)` returns the `indexer.Request` for one indexer, or `ErrCannotSearch` when the indexer cannot run the query (only: IMDb id without words and no `imdbid` support). Rules (details per operator in search-syntax.md):

1. Function:
   - season or episode set: `tvsearch` when caps list `tv-search` as available, else `search`;
   - else IMDb id set and caps list `movie-search` with `imdbid`: `movie`;
   - else `search`.
2. `season` is sent when the function is `tvsearch`, caps list `season` and the season is not 0; `ep` likewise and only together with `season`. `imdbid` is sent with `movie` as above, or with `tvsearch` when caps list `imdbid` for `tv-search` (that is, only when a season/episode is set). No other combination sends `imdbid`.
3. `q`: the positive words and phrases joined by spaces (each term's tokens joined by a space, terms in query order); not sent at all when `imdbid` is sent, marker included (the season/episode then goes as parameters where caps allow, else it is filtered locally only). Whenever the season (or the episode, with a season set) is not sent as a parameter, the marker `S02E05` / `S02` / `S00E01` (two-digit padded) is appended; when `season` is sent but the episode is not, the full marker (`S02E05`) is appended. An `ep:` without a season is filtered locally only. An IMDb id that is not sent, with no words (the marker does not count as a word): `ErrCannotSearch`.
4. `cat`: Newznab ids from `cat:` (aliases, numbers, Downstream categories' `indexerCategories`), kept only when `caps.HasCategory(id)` (the id is in the tree as a category or subcategory), without duplicates, in query order. `cat` is sent only when **every** positive `cat:` value keeps at least one id; otherwise (a value has no id in caps, or is a Downstream category without `indexerCategories`) it is not sent, because the indexer would drop results that the other value matches locally.
5. `maxage`: the upper age bound in days, rounded up; not sent when that is 0 or less. It is a common Newznab parameter and not checked against `supportedParams`.
6. `limit`: `caps.Limits.Max`, else `caps.Limits.Default`, else 100; never above 100. One page per indexer (no `offset` paging in M4).

Everything else is filtered locally by `Match` (`filter.go`): words, phrases, excludes, size, exact age, category, res/source/codec/hdr/audio/group, season/episode, year, IMDb id. `Match` is applied to every merged result after dedupe, so it also guards against indexers that ignore a parameter. Unknown values: a result with size 0 (unknown) fails any size bound, a result without a post date fails any age bound, and a post date in the future counts as age 0.

**Suggested category** (`SuggestCategory(ids, categories)`): first exact matches, then parent matches. (1) Take the result's ids from most specific to least (subcategories before parents, then ascending); for each id, the first category in store order whose `indexerCategories` contains exactly that id wins. (2) If none: the first category in store order whose `indexerCategories` holds the parent (`5000`) of one of the ids. (3) Else the Default category. The Default category takes part in (1) and (2) only with ids of its own. Example: "Movies" [2000] and "Movies UHD" [2045], ids {2000, 2045} → "Movies UHD".

### Fan-out (`service.go`)

`Service` is created with `search.New(Deps)` and runs with `Run(ctx)` (like `engine.Run`): `Run` starts the expiry loop and, when `ctx` ends, cancels every running indexer request and waits for them. Calls before `Run` or after it returned get `ErrNotRunning` (API: 503).

`Search(ctx, raw, sort)`:
1. Reads the enabled indexers and the categories from the store, builds `Env`, runs `Parse`.
2. **Run cache:** a search *run* is keyed by `(strings.TrimSpace(raw), sort)`. When a live run with that key exists, its current snapshot is returned (running or finished), and its expiry is renewed. This answers the UI's repeat POSTs. The reused snapshot gets its library flags recomputed, as on reads (below).
3. Otherwise a new run gets a random id and one entry per asked indexer (`indexer:` narrows the set; `indexers[]` lists only the asked ones, in `ListIndexers` order). All start as `searching`, each in its own goroutine owned by the service (`WaitGroup` + the service context, not the request context, because the run outlives the POST).
4. Per indexer: get caps (see "Caps cache"), `Plan` (`ErrCannotSearch` → `failed` with its plain message, no request), then look in the **response cache** (key: indexer id, indexer URL, encoded request without key; TTL 15 min, successful responses only). On a miss, call `Search` with a per-indexer deadline of **15 s** (`Deps.Timeout`, overridable in tests). Outcome → state `done` (with items), `timeout` (our deadline hit: `ctx.Err()` of the per-indexer context is `DeadlineExceeded` while the service context is live) or `failed` (anything else). When the service context itself ends (shutdown), the outcome is dropped: no snapshot, no status change. `durationMs` is wall time.
5. After each outcome, under the run lock: store the hits, rebuild the snapshot (below), increment `revision`, publish it to subscribers. `running` is false once no indexer is `searching`.
6. Indexer status in the store is updated from each outcome (table above) together with `last_search_at` when the indexer answered at all (done or failed with an `APIError`). Rate limits are kept in memory per indexer: until `RetryAfter` (or 1 h when absent) the indexer is not asked and is reported `failed` with its rate-limit message; a retry asks anyway. A response in the cache (step 4) is used before the backoff is checked, so a re-sort or facet click still shows it. A successful caps refresh (`RefreshCaps`, the indexer test) clears the backoff, since the key or URL may have changed.
7. The POST returns the snapshot as it is after step 3 (or after step 5 for runs answered entirely from caches, which then return with `running: false`).

**Snapshot build** (pure, deterministic for a given hit order): `Dedupe(hits)` → for each result: `ParseRelease(title)`, `SuggestCategory`, library flags → `Match` → `Score` → `SortResults(sort)`; `Facets(query, all parsed results)` counts over every result before `Match` (see "Facets"). `resultCount` per indexer counts visible results that have a source from that indexer. Problems come from `Parse`.

**Library flags on reads.** `Snapshot(id)` (GET) recomputes the library flags; when they changed, it increments `revision`, publishes and returns the new snapshot. The UI re-GETs after a grab, so `inQueue` shows up there.

**Retry** (`Retry(ctx, searchID, indexerID)`): 404 (`ErrNotFound`) when the run expired or the indexer was not part of it. When the indexer is still `searching`, the current snapshot is returned unchanged. Otherwise its hits are removed, it goes back to `searching` (bypassing the response cache and the rate-limit backoff) and the new snapshot is returned. Removing hits can change the ids of results that were first seen from that indexer (see "Dedupe").

**SSE.** `Subscribe()` returns a channel of `Snapshot` and a cancel func, with the engine broker's rules: it works before `Run` starts, never blocks, a full subscriber (256) is dropped and its channel closed, and every channel is closed when `Run` returns. Snapshots of one run are published in revision order. The API's `/api/events` handler reads both the engine and the search subscription and writes `search.snapshot` frames; a closed search channel ends the stream like a closed engine channel (the browser reconnects).

**Lifetime (decides the api.md open point "Search result lifetime").** A run and its snapshot live **15 minutes after the last access** (POST that hit it, GET, retry, grab). At most 50 runs are kept; the least recently used goes first. The response cache uses the same 15-minute TTL from the time of the response. Expired runs answer 404 "This search has expired. Run it again." Evicting or expiring a run that is still searching cancels its indexer requests. Rationale: long enough to read, filter and grab; short enough that ages and "in queue" flags do not go stale; one number for both caches.

### Caps cache

Caps are stored in `indexers.caps` (JSON of `indexer.Caps`) with `caps_fetched_at`. A search uses the stored caps when younger than **24 h**; otherwise it fetches them first (same 15 s deadline, counted inside the indexer's search time) and stores them. A failed refresh with stale caps stored uses the stale caps; with none stored, the indexer fails with the caps error. `RefreshCaps(ctx, indexerID)` (the indexer test) always fetches and stores. `UpdateIndexer` clears the caps when the URL or key changes.

### Dedupe (`dedupe.go`)

`Dedupe(hits []Hit) []Result`, `Hit` = one item from one indexer, in arrival order.

- **Key:** the normalized title (`NormalizeTitle`): trim whitespace; remove a trailing `.nzb` (any case) and a trailing bracketed tag (`[rartv]`), repeated until neither is left (so `name[tag].nzb` and `name.nzb[tag]` both lose both), trimming whitespace after each; lowercase; every run of characters that are not Unicode letters or digits replaced by one space; trimmed. `The.Expanse.S02E05.1080p-NTb` and `the expanse s02e05 1080p ntb` are equal.
- **Same guid:** a hit with a non-empty guid whose (indexer id, guid) pair appeared in an earlier hit is dropped before clustering (the later one is ignored, whatever its title or size). Hits with an empty guid are never dropped this way.
- **Size:** within one key, a hit joins the first existing cluster (in creation order) whose *anchor* size (the size of the cluster's first hit) is within 1 %: `|a - b| <= a / 100`, integer division on `int64` (anchor 1050: 1060 joins, 1061 does not). Otherwise it starts a new cluster. Size 0 (unknown) is not special: it joins only an anchor of 0.
- **Merged result:** `Title`, `Size` and `ID` come from the anchor hit; `PublishedAt` is the earliest non-zero post date of the sources (zero when no source has one); `Sources` keep every hit in arrival order; `Categories` is the union of Newznab ids, ascending, without duplicates (`nil` when no source has any). Results are returned in cluster creation order.
- **ID:** `r-` + the first 16 hex characters (lowercase) of SHA-256 over `normalizedTitle \x00 indexerID \x00 guid` of the anchor hit; when the anchor's guid is empty, its NZB URL takes the guid's place. It is stable across revisions of a run as long as the anchor hit stays (it can change after a retry of the anchor's indexer).

### Ranking and sorting (`rank.go`)

`Score(q, r, now) float64` in [0, 1], computed once per result and snapshot:

```
score = 0.50·title + 0.20·grabs + 0.15·complete + 0.15·fresh
title    = words(q) / max(words(q), titleWords(r))      // 1 when the title is exactly the query words; 1 when the query has no words
grabs    = min(1, log10(1 + G) / 3)                      // G = sum of known grabs over sources; 1000 grabs = 1
complete = min(3, sources(r)) / 3 · (0.5 if any source has Password else 1)
fresh    = 1 / (1 + ageDays / 30)                        // 1 today, 0.5 after 30 days
```

`words(q)` counts the positive title tokens of the query (`len(Tokens)` summed over `Query.Include`; excludes do not count), `titleWords(r)` is `len(r.Info.TitleWords)` (release parser rule 8; when the parser found no marker, all tokens count). When either is 0, `title` is 1. Known grabs are `Grabs >= 0`; `-1` (absent) adds nothing. `ageDays` is `now − PublishedAt` in fractional days, clamped at 0 for dates in the future; a zero `PublishedAt` (unknown) gives `fresh = 0`.

`SortResults(results, sort)` is stable and total:
- `relevance`: score descending
- `age`: `PublishedAt` descending (newest first; unknown dates last)
- `size`: size descending
- `grabs`: summed known grabs descending (0 when no source knows its grabs)

Ties, after the primary key of every sort: score descending, then `PublishedAt` descending, then `ID` ascending. An unknown sort value sorts like `relevance`. Tests can check exact order on fixed inputs (`now` is passed in).

`OrderSources(sources)` orders sources for a grab: not passworded first, then grabs descending (unknown `-1` after every known count, including 0), then post date descending (unknown last), then indexer name ascending; remaining ties keep input order. It returns a new slice (`nil` for an empty input) and leaves `sources` unchanged.

### Facets (`facets.go`)

**Disjunctive counting.** The UI ticks several values of one facet at once (`res:1080p res:2160p`, the same as `res:1080p,2160p`), so a facet must keep showing the values its own selection hides. Each facet counts the results that pass the full local filter of the query (`Match`) **except that facet's own positive values**:

| Facet | Left out of the filter for its own counts |
|---|---|
| category | positive `cat:` values (`Query.Categories`) |
| resolution, source, codec, hdr, audio, group | the facet's include list (`res:2160p`) |
| indexer | nothing (`indexer:` is not a local filter, see below) |
| size | `size:` |
| age | `age:` |

Everything else still applies: negations of the same facet (`-res:720p` keeps 720p out of the resolution facet), every other facet's filter, free text, season, episode, year and IMDb id. With no facet filter in the query every facet counts exactly the visible results. The mock (`web/src/api/mock/searchFacets.ts`) counts the same way.

**Limit: filters sent to the indexers.** Facets can only count what the indexers returned. A filter that `Plan` turned into a Newznab parameter has already narrowed the hits before the local filter runs, so its siblings cannot be counted beyond that: `cat:movies` is sent as the Newznab `cat` parameter when the indexer's caps list its ids, so the category facet shows no TV results even though `cat:` is left out of its own counts; an upper age bound (`age:<7d`) is sent as `maxage`, so the "Last month" and "Older" buckets hold only what the indexer returned anyway (usually nothing older than the bound); `indexer:` narrows which indexers are asked, so the indexer facet lists only the asked indexers. The same holds for `season:`/`episode:`/`imdb:` (sent as `season`, `ep`, `imdbid`), which are not facets. Ticking a second value starts a new search, which asks again with both values.

Facet order and labels: Category, Resolution, Source, Codec, HDR, Audio, Group, Indexer, Size, Age. Values are counted per result (HDR, audio: per value, so a `DV HDR10` result counts for both; indexer: per source indexer). Values sort by count descending, then value ascending, except size and age, which keep their bucket order (as the mock does); facets without values and buckets with count 0 are left out.

| Facet | Value | Operator |
|---|---|---|
| category | `suggestedCategory` | `cat:<opnorm(name)>` |
| resolution, source, codec, hdr, audio | display value (`WEB-DL`) | `<op>:<canonical spelling>`: the first accepted spelling in search-syntax.md's tables (`res:1080p`, `source:web-dl`, `codec:h265`, `hdr:hdr10+`, `audio:dts-hd`) |
| group | group as parsed | `group:<group>`, or `group:<opnorm(group)>` when it contains whitespace or `"` |
| indexer | indexer name | `indexer:<opnorm(name)>` |
| size | `Under 1 GB`, `1 to 5 GB`, `5 to 20 GB`, `Over 20 GB` | `size:<1gb`, `size:1gb-5gb`, `size:5gb-20gb`, `size:>20gb` |
| age | `Last 24 hours`, `Last week`, `Last month`, `Older` | `age:<1d`, `age:<7d`, `age:<30d`, `age:>30d` |

Bucket membership: size `< 1 GiB`, `[1, 5) GiB`, `[5, 20) GiB`, `≥ 20 GiB`; age `< 1 d`, `< 7 d`, `< 30 d` (cumulative, a result can be in several), `≥ 30 d`.

Details:
- Empty values are not counted: a result without `suggestedCategory`, resolution, source, codec or group adds nothing to that facet. Size 0 (unknown) is in no size bucket; a zero `PublishedAt` (unknown) is in no age bucket. Age is `now − PublishedAt`, clamped at 0 for dates in the future (such a result is in all three "Last …" buckets).
- Values are counted by their exact text (`NTb` and `ntb` are two group values). Ties of count sort by value ascending (byte order), then operator ascending.
- Indexer: a result counts once per distinct indexer id among its sources; the value is that source's indexer name. The operator is `indexer:<opnorm(name)>`, or `indexer:<id>` when `opnorm(name)` is empty.
- Group: `group:<group>` when the group consists only of letters, digits and `_`; otherwise `group:<opnorm(group)>`. A value whose operator would be empty after `opnorm` is left out.
- Canonical operator spellings: res `480p` … `2160p` as is; source `remux`, `bluray`, `web-dl`, `webrip`, `hdtv`, `dvdrip`, `dvd`; codec `h264`, `h265`, `av1`, `xvid`, `mpeg2`, `vc1`; hdr `dv`, `hdr10+`, `hdr10`, `hdr`, `hlg`; audio `aac`, `ac3`, `eac3`, `dts`, `dts-hd`, `dtsx`, `truehd`, `atmos`, `flac`, `opus`, `mp3`. A display value that is not in these tables uses `opnorm(value)`; a value that is empty after `opnorm` is left out.
- Category values are counted per `suggestedCategory`; the operator is `cat:<opnorm(name)>`.
- `Facets` returns `nil` when no facet has a value.
- `resultCount` per indexer in the snapshot stays a count of the visible results (see "Snapshot build"), not of the indexer facet's pool.

### Library flags

`alreadyDownloaded`: the normalized title (dedupe key) equals the normalized name of a **completed** history entry. `inQueue`: it equals the normalized name of a job still in the queue (`position` not null). Both come from `store.ReleaseNames` once per snapshot build, so a grab shows up in the next snapshot or GET. A grab names its job after the result title (`engine.AddRequest.Name`), which makes the match reliable for grabbed releases; NZBs added by hand match when their name is the release name.

### Grab

`POST /api/search/grab {resultId, category?, paused?}`:
1. `Service.Grab(ctx, resultID)` finds the result in a live run (`ErrNotFound` → 404 "This search has expired. Run it again."; renews the run), orders its sources (`OrderSources`) and fetches the NZB from the first one, each with a 60 s deadline. It checks the bytes with `nzb.Parse`; a fetch error or an NZB that does not parse (`nzb.ErrInvalid`, `ErrNoFiles`, `ErrTooLarge`) falls back to the next source. It returns `Grabbed{Title, SuggestedCategory, IndexerName, NZB}`, or, when every source failed, an error that matches `ErrGrabFailed` and whose text is the plain message of the last failure. Before `Run` or after it: `ErrNotRunning`.
2. The API handler resolves the category (`category` from the request, else `suggestedCategory`; unknown → 400, like `POST /api/nzb`) and calls `engine.AddNZB` with `Name` = result title, `FileName` = result title, `Source` = `store.SourceSearch`, `Paused`. It answers with the `Job` (200).
3. Errors: `ErrGrabFailed` → **502** with its text; `ErrNotFound` → 404; `ErrNotRunning` or engine not running → 503; an engine error after a successful grab → 500 (logged).

The UX flow's "Try another source" action is covered by the automatic fallback; `GrabRequest` gets no source field.

The NZB-by-URL path in `internal/api/nzb.go` is not reused for the fetch: the indexer fetch needs the key, Newznab error bodies and rate-limit mapping. The handler reuses `h.category` and the engine add.

### Plain messages (`errors.go`)

Shown in `IndexerSearchStatus.error` and grab errors. `<Indexer>` is the indexer name. `Message(name, err, timeout, retryAt)` gets the deadline that ended the request (0 when it was not our timeout), so a grab says 60 s.

| Cause | Message |
|---|---|
| our timeout | `<Indexer> timed out after 15 s.` (the passed deadline, in whole seconds) |
| `ErrKeyRejected` | `<Indexer> rejected the API key.` |
| `ErrRateLimited` | `<Indexer> reached its API limit. Downstream asks again after 14:05.` (backoff end as `HH:MM` in the daemon's local time zone; UTC in a container) |
| `ErrUnreachable` | `Could not reach <Indexer>.` |
| `ErrNotNewznab` | `<Indexer> did not answer like a Newznab indexer. Check the URL.` |
| `ErrNotNZB`, an NZB that does not parse | `<Indexer> did not return a valid NZB.` |
| `ErrNoSuchItem` | `<Indexer> no longer has this release.` |
| `ErrCannotSearch` | `<Indexer> cannot search by IMDb id.` |
| other `*APIError` | `<Indexer> answered: <description>` |
| anything else | `Search on <Indexer> failed. See the Downstream log.` (logged with the error) |

## Store (migration `0002_search.sql`)

- `indexers.caps` (JSON text, NULL until fetched) and `indexers.caps_fetched_at`.
- `search_history(query PRIMARY KEY, at)`: `AddRecentSearch` upserts the query with the current time and deletes all but the 10 newest; `RecentSearches` returns them newest first. Recorded by the API handler on every `POST /api/search` with a non-empty query.
- No table for saved searches: nothing can create one until the UI can save searches (ROADMAP D1 deferred). `GET /api/search/saved` returns `[]`.

Repository (`internal/store/indexers.go`, `search.go`): `ListIndexers` (by name, then id), `Indexer`, `CreateIndexer` (status `untested`), `UpdateIndexer` (nil `APIKey` keeps the key; URL or key change resets status to `untested` and clears caps), `DeleteIndexer`, `SetIndexerStatus`, `SetIndexerCaps`, `AddRecentSearch`, `RecentSearches`, `ReleaseNames`.

## API handlers (summary for the API task)

Follow `docs/api.md`; the patterns are `internal/api/servers.go` (CRUD and test) and `nzb.go`.

- `IndexerInput`: `name` non-empty, `url` http/https with host. When the URL has an `apikey` query parameter, the handler removes it; if the request has no `apiKey`, the removed value becomes the key. Stored URL: without `apikey`, as entered otherwise.
- `Indexer.status` in responses: `disabled` when not enabled (as for servers), else the stored status.
- `POST /api/indexers/{id}/test`: `Service.RefreshCaps` (stores caps and status). `POST /api/indexers/test`: `indexer.New(...).Caps` directly, nothing stored. Test errors: `ErrKeyRejected` → `key-rejected`, `ErrNotNewznab` → `not-newznab`, everything else → `unreachable`, each with a plain message; `caps` is set only when `ok`. `IndexerCaps.searchTypes` lists the available types as `search`, `tv-search`, `movie-search`.
- `POST /api/search`: empty or whitespace-only `query` → 400 "Type something to search for."; unknown `sort` → 400. No enabled indexer → 409 "Add an indexer in Settings to search." (the UI shows its own empty state first).
- `GET /api/search/recent` → `RecentSearch[]`; `GET /api/search/saved` → `[]`.
- DTOs: `durationMs` null while searching; `grabs` null when unknown; `detailsUrl` null when empty; `ReleaseSource.category` is the name of the most specific Newznab category from the indexer's caps (`TV > HD`, parent and subcategory joined with ` > `), else the id as text.
- Logging: indexer id and name, never the URL with its query.
