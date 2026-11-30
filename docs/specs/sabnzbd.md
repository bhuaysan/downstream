# SABnzbd API (as Sonarr, Radarr, Lidarr and Prowlarr use it)

Downstream answers the part of the SABnzbd API that the *arr apps call, so they can add it as a "SABnzbd" download client. This note lists what those clients send and what they parse. It is not a full SABnzbd reference: modes they never call are left out on purpose.

Primary sources, read on 2026-11-27. Line numbers refer to these commits.

| Key | Source |
|---|---|
| **S** | Sonarr `03f822c78293981e6e1459fbce59d11476b2107f` (develop), `src/NzbDrone.Core/Download/Clients/Sabnzbd/` |
| **S-core** | same Sonarr commit, other files under `src/NzbDrone.Core/` and `src/NzbDrone.Common/` |
| **R** | Radarr `401f1afbf47a5cf9ba552c17fe41b589581ec1cc` (develop) |
| **P** | Prowlarr `5de040e29f1169a3130e94bdca0bee02c7048a45` (develop) |
| **L** | Lidarr `723792986951fb35b8658a5a7804a5d6014aef1d` (develop). Readarr is archived and has the same client. |
| **SAB** | SABnzbd tag `4.5.5`, `sabnzbd/*.py` |
| **Docs** | https://sabnzbd.org/wiki/configuration/4.5/api |

Radarr, Lidarr and Readarr share Sonarr's client code; only setting names differ, plus the points marked "Radarr" below. Where Sonarr and SABnzbd disagree, Downstream follows what Sonarr parses, because Sonarr is the client.

## Transport
- URL: `http(s)://host:port[/urlBase]/api`. Sonarr adds a leading `/` to the URL base and appends `api` (S `SabnzbdProxy.cs` L38-44, L160). Downstream serves it at `/api` itself, so the URL base stays empty.
- Downstream dispatches on a `mode` parameter in the **query string** (`/api` and `/api/`); without one, `/api` stays an unknown REST route (401 without the main key, 404 with it). The *arr apps always put `mode` in the query.
- Every parameter is in the **query string**, also on POST: `mode` first, then the call's own parameters, then `apikey=…&output=json` (S `SabnzbdProxy.cs` L162-178). Sonarr sends `ma_username`/`ma_password` only when no API key is set; SABnzbd 4.x ignores those (SAB `interface.py` L370-399), and so does Downstream.
- `Accept: application/json`. Downstream always answers JSON, whatever `output` says.
- Method: GET for everything except `addfile`, which is POST multipart. Prowlarr's `addurl` is POST with all parameters in the query and an empty body (P `SabnzbdProxy.cs` L64-79).
- Downstream reads parameters from the query and, for POST, from the form, the same way SABnzbd merges them.
- The requests carry no `Origin` or `Sec-Fetch-Site` header, so `http.CrossOriginProtection` lets them through.

## Authentication and errors
- `apikey` must match the **SABnzbd key** (a separate key, not Downstream's main API key; see docs/api.md). `mode=version` needs no key (SAB `interface.py` L384-386).
- Errors are **HTTP 200** with `{"status": false, "error": "<text>"}`. Sonarr counts `status` as failed when it reads `"false"` case-insensitively (S proxy L250-274).
- Real SABnzbd answers a bad key with HTTP 403 and a plain-text body. Sonarr then only shows "Unable to connect to SABnzbd, HTTP request failed: [403:Forbidden]", because the body of a 4xx is not read (S-core `Http/HttpClient.cs` L106-120). Sonarr shows the helpful field error only when the message contains `API Key Incorrect` or `API Key Required` (S `Sabnzbd.cs` L416-438). So Downstream answers 200 with exactly these texts:
  - no `apikey`, or an empty one: `API Key Required`
  - wrong `apikey`: `API Key Incorrect`
- An unknown `mode`, or a `name` sub-command Downstream does not support: `{"status": false, "error": "not implemented"}`, the same text SABnzbd uses.
- The key is in the URL, so the request log must keep logging only the path, never the query. A wrong key is logged at WARN, like a 401 on the REST API.

## Modes the clients call
Order as in Sonarr; Radarr and Lidarr are the same.

| When | Calls |
|---|---|
| Test button (S `Sabnzbd.cs` L286-292) | `version`, then `get_config` (auth check), `get_config` (pre-check), `get_config` (category) |
| Health checks (`GetStatus`, L246-284) | `get_config` |
| Polling (`GetItems`, L186-195) | `queue&start=0&limit=0[&category=<cat>]`, then `history&start=0&limit=60[&category=<cat>]`. The 60 is Sonarr's `DownloadClientHistoryLimit` default (S-core `ConfigService.cs` L187-192). |
| Grab | `POST addfile&cat=<cat>&priority=<int>` |
| Remove (L197-214) | `queue&start=0&limit=0&category=…`; if the item is in it, `queue&name=delete&value=<id>&del_files=0\|1`; else `history&name=delete&value=<id>&del_files=0\|1&archive=0\|1` |
| Prowlarr only | `version`, `get_config`, `addfile`, `addurl` (no polling, no remove) |

Never called by any of them (grep over S, R, L, P): `retry`, `retry_all`, priority changes, pause/resume, `change_cat`, `server_stats`, `get_cats`, `fullstatus` (only for a relative `complete_dir`, which Downstream never reports). Downstream does not implement them.

### `mode=version`
`{"version": "4.5.5"}`. Sonarr matches `(\d+)\.(\d+)\.(\d+|x)` anywhere in the string and needs major ≥ 1 (S `Sabnzbd.cs` L38, L334-404). A string such as `"downstream"` or `"4.5"` fails the test with "Unknown Version". Downstream reports the fixed string `4.5.5`, the SABnzbd version whose API it follows, not its own version.

### `mode=get_config`
```json
{"config": {
  "misc": {"complete_dir": "/downloads/completed", "pre_check": false,
           "enable_tv_sorting": false, "enable_movie_sorting": false, "enable_date_sorting": false,
           "history_retention_option": "all", "history_retention_number": 1},
  "categories": [{"name": "*", "dir": "", "priority": -100, "pp": "3", "script": "None"},
                 {"name": "tv", "dir": "tv", "priority": -100, "pp": "", "script": "Default"}],
  "sorters": []}}
```
What Sonarr reads and why the values are these (S `SabnzbdCategory.cs` L8-66, `Sabnzbd.cs` L440-536):
- `misc` must not be null. `complete_dir` is the completed folder in effect (`Engine.PathsInEffect`), absolute, so Sonarr never falls back to `fullstatus`.
- `pre_check` false: with `true` Sonarr runs an extra version check.
- `enable_*_sorting` false and `sorters: []`: any active sorting fails the test ("Disable TV Sorting").
- `history_retention_option: "all"`: Sonarr then knows the client keeps completed items, so its "removes completed downloads" health check stays quiet (S `Sabnzbd.cs` L538-574).
- `categories`: one entry per Downstream category. The Default category is `"*"`; the others use their name in **lower case** (SABnzbd lowercases category names, SAB `misc.py` L249-261; Downstream names are unique case-insensitively). `dir` is the category's folder relative to the completed folder (`""` for none) and must not be null, nor end in `*` ("Enable Job folders" error). `priority`, `pp` and `script` are fixed values Sonarr does not interpret.
- The test looks up the configured category by exact, case-sensitive name. A blank Sonarr category only gets the warning "A category is recommended".
- The health check `DownloadClientRootFolderCheck` warns when `complete_dir` + `dir` is a Sonarr root folder or inside one (S-core `HealthCheck/Checks/DownloadClientRootFolderCheck.cs` L50-63). That is a user setup problem; the README says so.

### `mode=addfile` and `mode=addurl`
- `addfile`: multipart, one file part. Sonarr names the field `name` (S `SabnzbdProxy.cs` L53); SABnzbd also accepts `nzbfile` (SAB `api.py` L304-322), and so does Downstream. The file name is the release title plus `.nzb` (S-core `UsenetClientBase.cs` L43). Size limit as `POST /api/nzb` (100 MiB). Downstream checks the key before it reads the file: a file part before the key (when the key is not in the query) is `API Key Required`, and text fields before the key are kept up to 64 KiB in all (docs/api.md, "SABnzbd API").
- `addurl`: `name` is the NZB URL (Prowlarr). Any host the daemon can reach is allowed, internal ones included (docs/api.md, Decisions). It is fetched like `POST /api/nzb` with a URL, with the same naming rules and the same rule that the URL's query never reaches a name or a log line.
- `nzbname` (optional, never sent by the *arr apps) is the job name. Without it, an uploaded file's job name is its file name without `.nzb` / `.nzb.gz`, passed as `engine.AddRequest.Name`, so it wins over the NZB's `<meta type="name">`. Sonarr parses the release title from `filename`/`name` in the queue and history, so it must stay the title it uploaded.
- `cat`: compared case-insensitively. `""`, `*`, `default` and `none` mean the Default category (SAB `misc.py` L249-261). **Deviation:** SABnzbd puts a job with an unknown category into Default, where Sonarr then filters it out of its queue without a word. Downstream refuses it with `{"status": false, "error": "Unknown category tv. Create it in Downstream under Settings, Categories."}`.
- `priority` (S `SabnzbdPriority.cs`): `-2` (Paused) adds the job paused. Every other value (`-100` category default, `-1` Low, `0` Normal, `1` High, `2` Force) is accepted and ignored, because Downstream has no job priorities. Anything that is not an integer: `{"status": false, "error": "..."}`.
- `pp`, `script`: ignored.
- Success: `{"status": true, "nzo_ids": ["<job id>"]}`. Sonarr uses the first id for every later match (S `Sabnzbd.cs` L45-52), so the id must stay the same from the add answer through queue and history. Downstream uses its job id as is. An empty `nzo_ids` makes Sonarr reject the release.
- A file that is not a valid NZB, too large, or a URL that fails: `status: false` with the same plain texts as `AddNzbResult.items[].error` in docs/api.md.

### `mode=queue` (list)
```json
{"queue": {"paused": false, "slots": [
  {"nzo_id": "<job id>", "filename": "Show.S01E01.1080p.WEB-DL-GRP", "cat": "tv",
   "mb": "1024.00", "mbleft": "512.00", "percentage": "50", "index": 0,
   "status": "Downloading", "timeleft": "0:05:00", "priority": "Normal"}]}}
```
- Every job still in Downstream's queue, post-processing included, in queue order. `start` (default 0) and `limit` (0 means all) page it. `category` filters by category (case-insensitive, comma list allowed, `*` is Default).
- `slots` must always be an array, also when empty: a null makes Sonarr's poll throw (S `SabnzbdQueue.cs` L9-15). Radarr reads `queue` with `SelectToken("queue")`, so the wrapper key must always be there (R `SabnzbdProxy.cs` L127-129).
- `paused`: the whole queue is paused.
- `cat`: as in `get_config` (`*` or the lower-case name).
- `mb`, `mbleft`: strings with two decimals, from `SizeBytes` and `SizeBytes - DoneBytes` (MiB, 1024 × 1024). `percentage`: string, integer 0–100 of the download, rounded down, so `100` only once everything is downloaded.
- `index`: the job's queue position.
- `timeleft`: **string**, `H:MM:SS` (hours may exceed 23) or `D:HH:MM:SS`. Sonarr splits at `:` and accepts only 3 or 4 parts; anything else, and null, fails the whole poll (S `JsonConverters/SabnzbdQueueTimeConverter.cs` L15-28). `"0:00:00"` when the ETA is unknown or the job is not downloading.
- `priority`: always `"Normal"` (null fails the poll; S `SabnzbdPriorityTypeConverter.cs` L14-21).
- `labels` is not read and not sent.
- `status` must be one of the 16 names of `SabnzbdDownloadStatus` (S `SabnzbdDownloadStatus.cs`); an unknown string fails the whole poll. Mapping:

| Downstream state | `status` | Sonarr shows |
|---|---|---|
| `queued` | `Queued` | Queued |
| `paused` | `Paused` | Paused |
| `downloading` | `Downloading` | Downloading |
| `verifying` | `Verifying` | Downloading |
| `repairing` | `Repairing` | Downloading |
| `extracting` | `Extracting` | Downloading |
| `cleaning` | `Moving` | Downloading |

Sonarr also shows every slot as Paused while `queue.paused` is true (S `Sabnzbd.cs` L60-94).

### `mode=history` (list)
```json
{"history": {"paused": false, "slots": [
  {"nzo_id": "<job id>", "name": "Show.S01E01.1080p.WEB-DL-GRP", "category": "tv",
   "bytes": 1073741824, "download_time": 64, "status": "Completed", "fail_message": "",
   "storage": "/downloads/completed/tv/Show.S01E01.1080p.WEB-DL-GRP"},
  {"nzo_id": "<job id>", "name": "Show.S01E02.1080p.WEB-DL-GRP", "category": "tv",
   "bytes": 734003200, "download_time": 95, "status": "Failed",
   "fail_message": "Repair failed: not enough recovery blocks.", "storage": ""}]}}
```
- Finished jobs that are **not archived** (see delete), newest first. `start`/`limit` page by offset (Sonarr sends `start=0&limit=60`); `category` filters as in the queue. Jobs still in post-processing are in the queue, not here (SABnzbd lists them in history, but Sonarr treats both lists the same way, S `Sabnzbd.cs` L114-158).
- `slots` and the `history` wrapper are always present, as in the queue.
- `status`: `Completed` or `Failed`. `fail_message`: the history entry's `FailureReason` (`""` when completed). Sonarr turns a failed item into a failed download and grabs another release itself; it never calls `retry`.
- Sonarr turns `Failed` into a warning instead when `fail_message` is exactly "Unpacking failed, write error or disk is full?" (L114-158). Downstream never sends that text.
- `bytes`, `download_time`: **integers** (bytes, seconds), from `SizeBytes` and `Duration`, for failed jobs too.
- `category`: as `cat` in the queue (`*` for Default, else the lower-case name), so Sonarr's client-side filter matches.
- `storage`: the absolute output path (`OutputPath`), `""` for failed jobs. Sonarr remaps it through its remote path mappings, then walks up its parents and uses the highest one named like `name` (S `Sabnzbd.cs` L160-176). It may be a folder or a single file (S-core `DownloadedEpisodesImportService.cs` L83-113). `path` and `nzb_name` are not read and not sent.
- Sonarr stops tracking an item that disappears from both lists (S-core `DownloadMonitoringService.cs` L97-100), so a completed job must stay in this list until Sonarr deletes it.

### `mode=queue&name=delete` and `mode=history&name=delete`
- `value`: one job id, or a comma list. An unknown id, and for `mode=history` an id that is still in the queue, is skipped; SABnzbd answers `{"status": true}` anyway, and so does Downstream (`nzo_ids` lists the ids that were removed).
- **Queue delete**: removes the job from the queue. `del_files=1` deletes its incomplete folder, as `DELETE /api/queue/{id}?deleteFiles=true`; `del_files=0` keeps it.
- **History delete** (Downstream deviation, decided for M7): the entry is **archived**, never deleted, whatever `archive` says. It leaves this API's history list but stays in Downstream's own history (`GET /api/history`), where the user can still see, retry or delete it.
  - Sonarr sends `del_files=1&archive=1` for completed items after it imported them and deleted the output itself (S-core `DownloadEventHub.cs` L50-100, `DownloadClientBase.cs` L115-145), and `del_files=1&archive=0` for failed ones.
  - `del_files=1` deletes only what is left in the **incomplete** folder for that job, as SABnzbd does (SAB `api.py` L488-531). It never deletes the completed output: Sonarr has already moved or deleted it, and deleting a folder Sonarr hardlinked from would be data loss.
- `del_files` other than `0`/`1`: treated as `0`.
- A completed job has nothing left in the incomplete folder after post-processing, so for it `del_files=1` changes nothing on disk.
