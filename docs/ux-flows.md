# UX flows

How people use Downstream, which screens exist, what state each screen can be in, and how you move between them. This is the input for the visual direction and the D1 prototype. `DESIGN.md` covers how things look; this file covers what is on screen and why.

## Who uses it

- **One person or a small household**, self-hosting on a home server or NAS. They know what Usenet, indexers and NZBs are. Most are comfortable with a query language; some only type a title.
- **Balanced density.** Tables are compact enough to scan 50 results without scrolling much, but labels are plain words and nothing needs the docs to be understood. Advanced features (query operators, shortcuts) are there for those who want them and never in the way of those who don't.
- **Search is the main activity.** The queue mostly runs on its own; people check it, not watch it.
- **Desktop first.** The phone is for a quick look: is it done, pause it, retry it. Searching and grabbing on the phone must work, but it does not need to be pleasant at length. Tablet is treated as a narrow desktop.
- **Light and dark are equal.** The default follows the system (`prefers-color-scheme`); a toggle overrides it and is remembered in the browser.

## Information architecture

```
Downstream
├── Search            (landing page, "/")
├── Queue             ("/queue")
├── History           ("/history")
│   └── Job detail    (drawer over History or Queue; "/history/:id", "/queue/:id")
├── Settings          ("/settings")
│   ├── Servers
│   ├── Indexers
│   ├── Categories
│   ├── Paths
│   ├── Downloads     (speed limit, cleanup after success)
│   └── Apps          (connect Sonarr, Radarr, Lidarr, Prowlarr)
├── Onboarding        (full-screen flow, shown when no server is configured)
└── Login             (full screen, shown when the browser has no valid session; no URL of its own)
```

- **Search is the landing page.** M0 currently routes `/` to Queue; D1 moves Queue to `/queue`. Opening the app puts the cursor in the search field.
- **Navigation:** a left sidebar on desktop with the four sections and a live count badge on Queue (active jobs) and History (new failures since last visit). On phone it collapses into a bottom tab bar with the same four items.
- **Global status bar**, always visible (top of the content area on desktop, above the tab bar on phone):
  - Current speed and a tiny sparkline of the last minute
  - Queue summary: jobs left, total size left, ETA for the whole queue
  - Global pause/resume button
  - Speed limit indicator, if a limit is set (click to change it)
  - Free disk space for the download path, highlighted when low
  - Daemon connection dot (connected / reconnecting / offline)
- **Job detail** is a drawer, not a page, so you never lose your place in the list. It has its own URL so a link to a failed job works.
- **Settings sections** are tabs within one page on desktop and a list → detail on phone.
- **URLs carry state that is worth sharing or reloading:** the search query (`/?q=...`), active facets, the sort order, the open job.

## User flows

### Login

Trigger: the browser has no valid session. That happens on the first visit, after the session expires (30 days), or after the API key was changed. Any request or the event stream answering 401 leads here. The route stays in the address bar, so after the login you are back where you were.

1. Full-screen page without the sidebar and status bar: the `~/downstream` mark, one field "API key" and a "Log in" button.
2. The hint under the field says where the key is: the file `api_key` in Downstream's data folder, or `api_key` in `config.yaml`.
3. "Log in" trades the key for a session cookie. The field is cleared after every attempt; the browser never stores the key.
   - Wrong key: "That API key doesn't match." under the field.
   - Daemon not reachable: "Can't reach Downstream."
4. On success the app loads as usual (first run, if no server is configured yet).

If the daemon is down when the page loads, the app opens with the offline banner instead, and switches to the login page once the daemon answers and the session turns out to be invalid.

### 1. First run

Trigger: the UI loads and there is no news server configured.

1. **Welcome** screen: one sentence on what Downstream needs (a news server, and an indexer for searching) and a "Set up" button. A "Skip for now" link lets you in without setup; the status bar then shows a persistent "No server configured" warning that links back here.
2. **Add a server.**
   - Fields: name, host, port, TLS (on by default, port follows: 563 / 119), username, password, connections (default 8), priority (hidden on the first server, defaults to 0).
   - Presets are not offered; we do not maintain a provider list.
   - "Test connection" connects, logs in and reports one of: works (with the number of connections it could open), cannot reach host, TLS error, login rejected, too many connections. The error text says what to check.
   - "Save" is enabled before the test passes, but saving an untested server asks "Save without a working test?".
3. **Add an indexer.**
   - Fields: name, URL, API key. Paste a full URL that contains `apikey=` and the key is split out into its own field automatically.
   - "Test" fetches caps and shows what the indexer supports: search types (search, TV, movie) and its categories, collapsed into a short summary ("Supports TV and movie search, 42 categories").
   - "Skip" is allowed: without an indexer you can still add NZBs by hand.
4. **Done** screen: links to Search (if an indexer exists) or to Queue with the NZB drop zone highlighted. Categories and paths use defaults; a line says where files will go and links to Settings → Paths.

### 2. Search → grab → progress → history

1. Open the app (Search). Type `the expanse s02 res:1080p -hevc`.
   - Known operators are highlighted as you type. Typing an operator prefix (`res:`) shows completions (`720p`, `1080p`, `2160p`).
   - An invalid operator value is underlined with a short reason on hover/focus ("size: needs a number with a unit, like 2GB"); the search still runs with that term treated as free text.
2. Press Enter. Results stream in per indexer.
   - A row of indexer chips shows each indexer's state: searching, done (count), failed, timed out.
   - The table shows the first results as soon as the fastest indexer answers. It does not reorder under the cursor: later results are inserted below a "N more results arrived" line until the user clicks it or all indexers are done.
3. Narrow down with **facets** in a sidebar (desktop) or a filter sheet (phone):
   - Category, resolution, source, codec, HDR, audio, group, indexer, size range, age range.
   - Each facet value shows its count. Picking a facet adds the matching operator to the query text, so the query bar is always the full truth and can be copied.
4. Each **result row** shows: title (release name, wrapping or truncated with full name on hover), size, age, parsed tags (resolution, source, codec, HDR), group, number of indexers that have it, grabs, and badges for "already downloaded" and "in queue".
   - Expanding a row shows the full release name, every source indexer with its own age/grabs, the category, and a link to the indexer's details page.
5. **Grab** with one click on the row's grab button (or `Enter` on the focused row).
   - The category is picked from the indexer's category mapping. A small arrow next to grab opens a menu to choose another category or "Grab paused".
   - The row switches to "Queued" in place and a toast says "Queued *name*" with a "Show in queue" link. No navigation happens.
   - A grab that fails (every source failed, or the NZB is invalid) shows an error toast with the reason the daemon gives. Grab already tries the next source on its own, so there is no "Try another source" action. If the search has expired, the toast offers "Run it again" instead.
6. Watch progress in the status bar, or open **Queue** to see the job move through `queued → downloading → verifying → repairing → extracting → cleaning`.
7. When it finishes, the job leaves the queue and appears at the top of **History** as completed, with its final path. Failed jobs also land in History, marked failed, and bump the History badge.

### 3. Manual add

- **Drop an NZB** anywhere in the app window. A full-window overlay says "Drop to add to queue". Several files at once are allowed.
  - After the drop, a small dialog lists the files with a category picker for each (default: guessed from the name, else "Default") and an "Add paused" toggle. Enter confirms.
- **Paste a URL** that points to an NZB: "Add NZB" button in Queue (and `a` shortcut) opens the same dialog with a URL field. Pasting a URL anywhere outside an input field opens it pre-filled.
- **Pick a file** with the same "Add NZB" button for people who do not drag and drop (and on phone).
- Errors in the dialog, per file: not an NZB, NZB has no files, URL unreachable, URL returned HTML (common with indexer login pages). The other files are still added.
- A **watch folder** (M2) adds jobs without the UI; they just appear in the queue with a "from watch folder" source.

### 4. When something goes wrong

Each problem says what happened, what Downstream already did about it, and what the user can do. Problems that need the user show up in the status bar until resolved.

| Problem | Where it shows | What the user sees and can do |
|---|---|---|
| **Articles missing** on the first server | Job detail log only | Nothing to do; Downstream tried the next server. Logged as "Fetched 312 articles from backup server *name*". |
| **Articles missing on every server** | Job row, job detail | Job keeps going; the row shows "1,204 articles missing (0.8%)". If par2 can repair it, nothing else happens. |
| **Repair failed** (not enough recovery blocks) | Job moves to History as failed | Reason: "Repair failed: needs 140 more recovery blocks, none left on any server." Actions: Retry (fetch again, maybe a server has caught up), Delete, Open files anyway. |
| **Extract failed** (bad archive, password) | History, failed | Reason from the tool, cleaned up ("Archive needs a password"). Actions: Retry extract, Delete, Open folder path. |
| **Indexer down** or timing out during search | Indexer chip in search, error banner above results | "*Indexer* timed out after 15 s. Results from the other 3 indexers are shown." Action: Retry this indexer. |
| **Indexer API key rejected** | Search banner, Settings → Indexers row | "*Indexer* rejected the API key." Link: "Check key in Settings". |
| **Server rejects login** | Status bar warning, Settings → Servers row | "Login to *server* failed. Downloads use your other servers." If it was the only server, downloads pause and the warning says so. |
| **Server unreachable / too many connections** | Same as above | Downstream retries with backoff; the warning says when it tries next. |
| **Disk full** (or below a safety margin) | Status bar error, Queue banner | Downloads pause automatically. "Downloads are paused: only 1.2 GB is free on /downloads, and the current job needs about 8 GB." Action: Resume (after freeing space). |
| **Session ended** (key changed, 30 days passed) | Login page | Any 401 from a request or the event stream replaces the app with the login page; the event stream stops reconnecting. |
| **Daemon offline** | Full-width banner, connection dot | "Can't reach Downstream. Retrying…" Data stays visible but is greyed out and actions are disabled. Reconnects and refreshes on its own. |

## Screen inventory and states

Every screen handles these shared states the same way:

- **Loading (first load):** skeleton rows in the shape of the real content. No spinners for content areas.
- **Refreshing:** keep showing the old data; never blank the screen.
- **Offline daemon:** the global banner; content stays visible, read-only.
- **Error (request failed):** inline message where the content would be, with "Try again". Never only a toast.

Screen-specific states:

### Search
| State | What is shown |
|---|---|
| No indexer configured | Explains that search needs an indexer, button "Add indexer". The NZB drop zone still works. |
| Idle (no query) | Query field focused, recent searches (last 10), saved searches (shown; saving one from the UI comes later, see ROADMAP), a one-line syntax hint with a link to the syntax help. |
| Searching | Indexer chips spinning; skeleton rows until the first indexer answers. |
| Results | Facets, table, result count, sort control (relevance, age, size, grabs). |
| Partial | Results from the indexers that answered, plus a banner naming each failed indexer and why, with "Retry". |
| Still searching | One indexer has answered and another is slow. Its chip reads "still searching", and the results of the others stay in the table. |
| Expired | The daemon no longer knows the search (it keeps a search for 15 minutes after its last use). A banner says "This search has expired. Run it again." with a "Run it again" button. The last results stay below, marked "What you see below is from before." |
| No results | "No results for *query*", shows which filters/operators are active and offers removing them one by one. |
| All indexers failed | Error panel listing each indexer and its error; "Retry all". |
| Query error | The query still runs; the invalid part is underlined with its reason. |
| Syntax help | Popover/sheet listing every operator with an example. |

### Queue
| State | What is shown |
|---|---|
| Empty | Drop zone filling the area: "Drop NZB files here, paste a link, or search for something." Buttons: Add NZB, Go to search. |
| Active | List of jobs: name, category, state, progress bar, size done / total, speed, ETA. Current job at the top. |
| Paused (global) | Banner "All downloads paused" with Resume; jobs keep their individual state. |
| Paused (job) | Row muted, "Paused" label, resume button. |
| Post-processing | Row shows the stage (verifying, repairing 34%, extracting 2/5) instead of download progress. |
| Problem on a job | Missing articles count, warning style; detail in the drawer. |
| Paused by the engine | The engine paused the job because its files changed on disk. The row shows the reason. A warning banner names the job ("*name* was paused: its folder was removed from the disk." or "… its files on disk changed or could not be saved.") and has one action, "Resume job". The action appears only while the job is in the queue. |
| Many jobs (more than 100) | The list is windowed: only the rows on screen, with a few above and below, are drawn, so long queues stay fast. Header shows totals; "Move to top/bottom" in the row menu and Shift+arrow keys reorder. *Later (ROADMAP): drag to reorder on desktop.* |
| Selection | Checkboxes appear; bulk actions: pause, resume, delete, move to top. *Later (ROADMAP): change category for the selection.* |
| Drop overlay | Full-window overlay while dragging a file. |

Job row actions: pause/resume, move up/down/top/bottom, change category, delete (with "Also delete downloaded files" checkbox), open detail.

### Job detail (drawer)
| State | What is shown |
|---|---|
| Downloading | Files in the job with per-file progress, servers used and articles per server, missing count, par2 status (held back / fetched). |
| Post-processing | Stage timeline with the current stage highlighted and its progress. |
| Completed | Final path (copyable), size, duration, average speed, stage timeline with durations. |
| Failed | The failing stage, the reason in plain words, the raw tool output collapsed underneath. One button per retry the daemon offers (Retry download, Retry repair, Retry extract), and Delete entry. A failed job with no retry on offer, such as one that failed on damaged articles, shows no retry button, only the hint "A retry would fail the same way, so none is offered. Grab the release again from search, or delete this entry." |
| Log | Chronological stage log, always available as a tab. |

### History
| State | What is shown |
|---|---|
| Empty | "Finished downloads show up here." |
| List | Name, category, status (completed / failed), size, finished at, duration. Filters: status, category, text. Newest first. |
| Failed filter | Quick filter chip "Failed (3)" when there are failures. |
| Many entries | Paged or virtualised; text filter searches names. |

Row actions: open detail, retry (failed only), delete entry, delete entry and files.

### Settings
| Section | Contents and states |
|---|---|
| Servers | List ordered by priority (Move up/down and Shift+arrow keys; drag to reorder later, see ROADMAP), each with status (ok / login failed / unreachable / disabled), connections, last test result. Add / edit form with Test. Empty: "Add your first server". Deleting the last server warns that downloads stop. |
| Indexers | List with status and last search time. Add / edit with Test; the caps preview shows supported search types and categories. Empty: explains that search needs one. |
| Categories | Name, target folder, which indexer categories map to it, post-processing on/off. A "Default" category always exists and can't be deleted. |
| Paths | Download (incomplete) folder, completed folder, watch folder; each shows free space and whether it is writable. |
| Downloads | Speed limit (empty or 0 = no limit), what to do after success (delete par2/archives). |
| Apps | Intro line, then the values to enter in Sonarr, Radarr, Lidarr or Prowlarr as a "SABnzbd" download client: Host and Port (from the address bar), Use SSL (on when the page is on https), URL Base (empty), API Key (monospace, with a Copy button that confirms in a toast; the copy fails with a hint on plain http, where browsers have no clipboard) and the category names as the app must type them (lower case, `*` for Default) with a link to Categories. A note says the main API key does not work there. "Generate new key" asks first (every connected app needs the new key), then shows the new key. States: loading skeleton, load error with "Try again", offline (button disabled), key creation failed (error toast). |
| Form states | Unsaved changes (Save / Discard bar), saving, saved (brief inline confirmation), validation errors next to the field, server-side error at the top of the form. |

### Login
| State | What is shown |
|---|---|
| Idle | Field empty and focused, "Log in" enabled. |
| Logging in | Button shows the pending state. |
| Wrong key | Inline error under the field; the field is cleared. |
| Daemon unreachable | Inline "Can't reach Downstream."; trying again is up to the user. |

### Onboarding
Welcome, Server, Indexer, Done (see flow 1). Each step: idle, testing, test passed, test failed (with reason), saving.

### Global
| Element | States |
|---|---|
| Status bar | idle (no jobs), downloading, paused, speed-limited, post-processing only, warning (server login failed, no server), error (disk full) |
| Connection | connected, reconnecting (after a short drop, no banner for the first 3 s), offline (banner) |
| Toasts | success (auto-dismiss), error (stays until dismissed), with optional action |
| Not found | Simple page with a link to Search |

## Keyboard shortcuts

Shortcuts never fire while typing in an input, except `Esc`. `?` shows them all in a dialog.

| Key | Where | Action |
|---|---|---|
| `/` | anywhere | Go to Search and focus the query field |
| `g` then `s` / `q` / `h` / `,` | anywhere | Go to Search / Queue / History / Settings |
| `p` | anywhere | Pause or resume all downloads |
| `a` | anywhere | Add NZB (file or URL) |
| `?` | anywhere | Show shortcuts |
| `Esc` | anywhere | Close drawer / dialog / popover; in the query field, blur it |
| `j` / `k` or `↓` / `↑` | lists | Move focus to the next / previous row |
| `Enter` | search results | Grab the focused result |
| `Shift+Enter` | search results | Grab with category picker |
| `o` or `→` | lists | Expand row (search) / open detail drawer (queue, history) |
| `x` | lists | Select the focused row |
| `Space` | queue | Pause or resume the focused job |
| `r` | history | Retry the focused failed job |
| `Delete` | queue, history | Delete the focused (or selected) jobs, with confirmation |

All shortcuts have a visible equivalent (button or menu item); nothing is keyboard-only.

## Open questions

- **"Already downloaded" badge:** needs search to match results against history (M4). The prototype shows the badge from mock data.
