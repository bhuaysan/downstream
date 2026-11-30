# UX flows

How people use Downstream, which screens exist, what state each screen can be in, and how you move between them. It describes the D2 "Fjordkarte" UI as built (layout "Laufleiste"). `DESIGN.md` covers how things look; this file covers what is on screen and why. The approved prototype was `.impeccable/reference/d2-prototype/`; it is no longer in the tree but is kept in tag `v0.0.4`, where `start.html` lists every screen and state.

## Who uses it

- **One person or a small household**, self-hosting on a home server or NAS. They know what Usenet, indexers and NZBs are. Most are comfortable with a query language; some only type a title.
- **Airy, not dense.** Rows are 56 px tall and the type is larger than in D1; fewer results per screen is an accepted cost. Labels are plain words. The query operators and shortcuts are there for those who want them and never in the way.
- **Search is the main activity.** The queue mostly runs on its own; people check it, not watch it.
- **Desktop first**, at a desk in the evening on a large monitor. The phone is for a quick look: is it done, pause it, retry it. Searching and grabbing on the phone work too.
- **Dark first, light complete.** The dark theme "Fjord" is the default; the light theme "Papier" is a full alternative. The theme follows the system until the user picks System, Light or Dark; the choice is remembered in the browser.

## Information architecture

```
Downstream
├── Search            (landing page, "/", query in "?q=")
├── Queue             ("/queue"; job detail column "/queue/:id")
├── History           ("/history"; inline detail "/history/:id")
├── Settings          ("/settings", sections "/settings/:section")
│   ├── Servers
│   ├── Indexers
│   ├── Categories
│   ├── Paths
│   ├── Downloads     (speed limit, cleanup after success, post-processing tools)
│   ├── Login         (user name and password, or no login)
│   └── Apps          (SABnzbd values for Sonarr, Radarr, Lidarr, Prowlarr)
├── First run         ("/welcome", full screen)
└── Login             (full screen when the browser has no valid session; no URL of its own)
```

- **Top bar** (48 px, edge to edge): the wordmark, the four sections as a segmented control in the middle (Queue carries the number of running jobs, History the number of new failures), then the connection state (only while the event stream is not open: "Connecting", "Reconnecting" or "Offline"), the theme choice and "Add NZB". Narrower windows drop the theme choice below 1000 px (it stays in Settings › Appearance), the connection word between 760 and 999 px (the shape stays) and the section icons below 920 px. Free space is not in the top bar: low disk space shows as a run bar warning.
- **Run bar**, floating over the bottom of every page, 16 px in from the edges. It shows what is running now: pause all, the state and its line, the current job's name over its depth band, the speed (with "limit X" when a limit is set, linking to Settings › Downloads), the queue summary and "Open queue". Below 1100 px the queue summary and the limit link go; on the phone only pause, the job with a one-line state and the opener stay. Server and disk warnings appear as a second row in the run bar.
- **Queue sheet**: "Open queue" pulls the queue up out of the run bar as a sheet over the page. It lists the jobs, links each to its detail, has "Job details" and closes with the button, `Esc` or a route change. "Add NZB" (top bar, `a`, a dropped file or a pasted link) opens the same sheet in its Add NZB mode.
- **Phone** (under 760 px): the sections move to a bottom tab bar, the theme choice moves to Settings › Appearance, side columns become a list/detail switch or a bottom sheet.
- **Details stay in place.** An open job is a column on the Queue page; a finished one opens inline under its row in History. Both have their own URL so a link to a failed job works.
- **URLs carry state worth sharing or reloading:** the search query (facets are part of it), the open job, the open history entry, the settings section.

## User flows

### Login

Trigger: the browser has no valid session (first visit, the 30-day session ended, the API key or the login settings changed). Any request or the event stream answering 401 leads here. The route stays in the address bar, so after the login you are back where you were.

The page first asks `GET /api/auth` (open to everyone) for the login mode. The app does the same on load, before anything else:
- `off`: no login. The app opens at once, and Settings shows no "Log out".
- `setup`: a fresh install. The app opens the first-run setup at `/welcome` without a login (flow 1).
- `password` or `apikey`: the session check decides, and a 401 shows this page.

1. Full-screen page without top bar or run bar: the wordmark, the theme choice, the heading "Log in", the fields "User name" and "Password" (with a show/hide button) and "Log in".
2. Under the form, a quiet button "Log in with the API key instead" swaps in the API key form (one field "API key" with show/hide); "Log in with a user name and password" swaps back. The key form keeps its hint: the file `api_key` in Downstream's data folder, or `api_key` in `config.yaml`.
3. In mode `apikey` (no user is set up yet) only the key form is shown, with the extra hint that a user name and password can be set up in Settings, under Login.
4. "Log in" trades the credentials for a session cookie. Password and key are cleared after every attempt; the browser never stores them.
   - Wrong user name or password: "That user name or password doesn't match." under the password field, both fields marked.
   - Wrong key: "That API key doesn't match." under the field.
   - Too many failed tries (429): the daemon's text ("Too many failed logins. Wait a minute and try again.").
   - Daemon not reachable: "Can't reach Downstream."
5. On success the app loads as usual (first run, if no server is configured yet).

If the daemon is down when the page loads, the app opens with the offline banner instead, and switches to the login page once the daemon answers and the session turns out to be invalid.

### 1. First run

Trigger: the app loads with no news server and the setup has not been offered in this browser before. It runs at `/welcome`, full screen, with the steps listed in a 288 px column on the left (Welcome, News server, Indexer, Done; done steps get the done mark). Opened with a server already saved, it starts at the first step that is still missing.

On a **fresh install** (login mode `setup`) nobody is logged in yet, so the app opens `/welcome` straight away, without asking for a login, and the list has a step **Login** after Welcome (step 1a below). The daemon only allows this while nothing is set up and no server exists.

1. **Welcome:** what Downstream needs (a news server, and an indexer for searching), "Set up" and "Skip for now". Skipping lets you in; the run bar then shows "No news server" with "Add a server". On a fresh install there is no "Skip for now", because nothing can be used before the Login step.
1a. **Login** (fresh install only): "How to log in" with two choices.
   - "User name and password" (default): user name, password and "Repeat the password". The page checks that the password has at least 8 characters and that both match; the daemon's 400 texts are shown at the top as they come.
   - "No login": a warning says that anyone who can reach this address can add, change and delete downloads, so use it only on a network you trust.
   - "Save and continue" calls `POST /api/setup/login`, which also logs this browser in; the steps after it run logged in. Passwords are cleared after the request. "Back" returns to Welcome; once saved, Welcome continues to the News server step.
2. **News server:** name, host, port, TLS (on by default; the hint says 563 with TLS, 119 without), connections (default 8), username, password, in the six-column editor grid.
   - "Test connection" connects and logs in, then reports one of: works (with the number of connections that opened), cannot reach host, TLS error, login rejected, too many connections. The text says what to check.
   - "Save and continue" saves and moves on; "Back" returns to Welcome.
3. **Indexer:** name, URL, API key. Pasting a full URL that contains `apikey=` splits the key into its own field.
   - "Test" fetches caps and shows a short summary of the search types and categories.
   - Skipping is allowed: without an indexer you can still add NZBs by hand.
4. **Done:** says where finished downloads go (with a link to Settings › Paths) and offers "Go to Search" (primary) and "Open the queue", or only "Open the queue" when there is no indexer.

### 2. Search → grab → progress → history

1. Open the app (Search). Type `the expanse s02 res:1080p -hevc` in the 64 px query field.
   - Operators are highlighted as you type, and a ghost completion follows an operator prefix (`res:` → `1080p`).
   - A part the parser cannot use is underlined, and a notice above the results says why ("size: needs a number with a unit, like 2GB"); the search still runs with that part as free text.
2. Press Enter. Each indexer reports in the filter column: searching, a result count, failed or timed out, or "not asked" when `indexer:` narrows the search.
   - Results show as soon as the first indexer answers. The table does not reorder under the cursor: later results wait behind "N shown, M more arrived" until you take them in or all indexers are done.
   - The facts line says "N results · K duplicates merged · X of Y indexers answered", beside the sort control (best match, newest first, largest first, most grabbed).
3. Narrow down in the **filter column** (288 px, left; a bottom sheet "Filters · n" with "Show results" on the phone): Category, Resolution, Source, Codec, HDR, Audio, Group, Size, Age and Indexer, each value with its count. A group counts without its own selection, so a second resolution or indexer can be ticked next to the first. Ticking a value edits the query text, so the query is always the full truth; "Clear filters" removes them.
4. Each **result row** shows the release name (breaking after dots, dashes and underscores) with its parsed attributes as a muted line under it, the size, the age, the sources ("2 indexers", which opens the list of sources with their age, grabs, category and details link) and the state or Grab.
5. **Grab:** with a mouse the Grab button appears on hover or focus; a release downloaded before says "Downloaded" there at rest. Without hover (touch) every row shows an outlined Grab. The arrow next to it picks another category or "Grab paused".
   - The release name travels from the row into the run bar (skipped with reduced motion). The row turns to "Queued" in place and a toast says "Queued *name*". No navigation happens.
   - A grab that fails (every source failed, the NZB is invalid) shows an error toast with the daemon's reason. If the search has expired, the toast offers "Run it again".
6. Watch the job in the run bar, pull up the queue sheet, or open **Queue** to follow it through `queued → downloading → verifying → repairing → extracting → cleaning`.
7. When it finishes, the job leaves the queue and appears at the top of **History**. A failure also raises the History count in the top bar.

### 3. Manual add

- **Drop NZB files** anywhere in the window. A full-window overlay says "Drop to add to queue"; several files at once are allowed. The queue sheet opens in its Add NZB mode with the files listed.
- **Add NZB** in the top bar (or `a`) opens the same form: a drop zone with a file picker beside a link field, the category and "Add paused". Files and a link can go in one submit. Pasting a link anywhere outside a field opens it filled in.
- Errors are shown per file: not an NZB, too large, the link returned a web page, the link could not be reached. The other files are still added.
- The **watch folder** (Settings › Paths) adds jobs without the UI; they just appear in the queue.

### 4. When something goes wrong

Each problem says what happened, what Downstream already did about it, and what the user can do. Problems that need the user show up in the run bar until resolved.

| Problem | Where it shows | What the user sees and can do |
|---|---|---|
| **Articles missing** on the first server | Job detail, "Articles by server" | Nothing to do; the next server by priority delivered them. |
| **Articles missing on every server** | Job detail | "N articles are missing on every server." par2 repairs them if it can; the held-back recovery volumes are fetched as needed. |
| **Repair failed** | History, failed | Reason such as "Repair failed: needs 1006 more recovery blocks, only 100 are left to download." Actions: the retries the daemon offers (Retry download, Retry repair), Delete entry. |
| **Extract failed** | History, failed | The tool's message ("Extracting agent.7z failed"), the raw tool output collapsed underneath. Actions: Retry download, Retry repair, Retry extract, Delete entry. |
| **No retry can help** (damaged articles) | History, failed | No retry button; the hint says a retry would fail the same way and suggests grabbing the release again or deleting the entry. |
| **Indexer down or timing out** during a search | Notice above the results, filter column | "*Indexer* timed out after 15 s. Results from the other N indexers are shown." with "Retry *indexer*". |
| **Indexer API key rejected** | Notice in Search, Settings › Indexers status | "*Indexer* rejected the API key." with a retry; Settings shows "Key rejected". |
| **Every indexer failed** | Search panel | "No indexer could answer", each indexer with its error, "Retry all" and "Indexer settings". |
| **Server login failed** or unreachable | Run bar warning row, Settings › Servers status | The daemon's message ("Login to *server* failed. Downloads use your other servers.") with "Check the server". |
| **Disk low / disk full** | Run bar warning or error row | Downloads pause when writing fails or the disk is full; the message says how much is free and what the job needs, with "Resume". |
| **Job paused by Downstream** (its folder vanished or its files changed) | Run bar row, the job's notice in the queue and its detail | "*name* was paused: its folder was removed from the disk." with "Open the job"; the detail has "Resume job". |
| **Session ended** | Login page | Any 401 replaces the app with the login page; the event stream stops reconnecting. |
| **Daemon offline** | Banner under the top bar, connection state, run bar | See "Offline" below. |

## Screen inventory and states

Every screen handles these shared states the same way:

- **Loading (first load):** skeleton rows in the shape of the real content that breathe instead of shimmering. No spinners for content areas.
- **Refreshing:** keep showing the old data; never blank the screen.
- **Offline:** the banner; content stays as it was, at full contrast, but read-only.
- **Error (request failed):** an inline notice where the content would be, with "Try again". Never only a toast.

### Run bar and queue sheet
| State | What is shown |
|---|---|
| Downloading | Pause, "Downloading" with "% · time left", the job name over its depth band and percentage, speed (and "limit X"), "Queue done in …", the queue summary, "Open queue". |
| Post-processing | The stage word (Verifying, Repairing, Extracting, Cleaning up) and its percentage. |
| All paused | Play button, "Paused · All downloads", speed 0, "Queue paused". |
| Nothing running | "Nothing running", with "Queue is empty" or "Every job in the queue is paused." |
| Warning / error | A second row per warning: shape and word ("Server login failed", "Disk almost full", "Paused by Downstream", "No news server"), the message and its action. |
| Offline | "Last seen HH:MM", "Connection lost", speed "Unknown". |
| Sheet open | The queue over the page, "Job details" and close; the opener reads "Close queue". On the phone it covers the page above the run bar. |

### Search
| State | What is shown |
|---|---|
| No indexer configured | "Search needs an indexer", with a way to Settings. The drop target still works. |
| Idle (no query) | The query field, a one-line syntax hint with "All operators", recent searches (last 10), saved searches (none can be saved from the UI yet), and the indexers with their status in the side column. |
| Searching | Skeleton rows until the first indexer answers; indexers marked "searching". |
| Results | Filter column, facts line, sort, results table. |
| One indexer failed or timed out | The results of the others, plus a notice per failed indexer with its reason and a retry button. |
| Still searching | "*Indexer* is still searching" while the others' results stay in the table. |
| Expired | "This search has expired": Downstream keeps a search for 15 minutes; what is shown is from before. "Run it again". |
| No results | "No results for *query*", with each operator that narrows it as a removable chip. |
| All indexers failed | "No indexer could answer", each with its error, "Retry all". |
| Query problem | "Part of the query could not be used as written", with the reason per part. |
| Could not start | "The search could not start" with the reason and "Try again". |
| Syntax | "Syntax" in the query field opens the list of operators with examples. |

### Queue
The job list beside the job detail column (wide screens: `/queue` shows the running job's detail). Below 1100 px the two take turns: `/queue` shows the list, `/queue/:id` the detail with "Back to queue".

| State | What is shown |
|---|---|
| Empty | A drop zone: "Drop NZB files here, paste a link, or search for something", with Add NZB and Go to search. |
| Active | Rows with the name, its depth band and percentage, the state word with its line (size done of total, speed, time left; "next in line" for queued jobs) and the category. The open job is raised with a 1 px edge. |
| All paused | Notice "All downloads are paused. Jobs keep their place. Post-processing goes on." with Resume; the downloading job reads "Waiting · resumes with the queue". |
| Paused job | The row's state reads "Paused"; play button in the row. |
| Post-processing | The stage word and its percentage instead of download progress. |
| Paused by Downstream | The job's notice "Paused by Downstream" with the reason and "Resume job". |
| Many jobs | The list is windowed, so long queues stay fast. |
| Selection | Checkboxes appear on hover or focus (always on touch); bulk pause, resume, delete, move to top. |
| Drop overlay | Full-window overlay while dragging a file. |

Row actions (the row's menu): open details, pause/resume, move to top or bottom, change category, delete (with "Also delete downloaded files").

### Job detail (Queue column)
| Part | What is shown |
|---|---|
| Head | Name, size, category, source; Pause/Resume, Move to top, Delete…. |
| Stage route | The seven stages as segments with how long each took; the current one in progress. |
| Facts | Downloaded, speed, left, category (or the stage and its progress during post-processing). |
| Articles by server | Each server with its priority and how many articles it delivered; missing articles and held-back par2 volumes in a line under it. |
| Files / Log | Tabs: every file with its band, size and state; the chronological stage log. |

### History
A filter column (Status with "Failed (n)", Category, Name contains) beside the table. Below 1100 px the category moves under the name; on the phone the filters become chips above the list.

| State | What is shown |
|---|---|
| Empty | "Finished downloads show up here". |
| List | Release, category, size, finished (with how long it took), state (Completed / Failed). Newest first, "N entries" at the end. |
| Inline detail | Opens under its row: the stage route, then for a failure the reason box with the retries on offer, the raw tool output and "Delete entry…"; then facts (final path on its own row, size, time taken, average speed, or failed at, ran for, category); "Copy path" for a completed job. |
| Delete | An inline confirmation with "Also delete its files". |

### Settings
A section column (Servers, Indexers and Categories with counts; Paths, Downloads, Login, Apps; then Appearance with the theme choice, Keyboard shortcuts and Log out, which is hidden while the login is off) beside the open section. On the phone `/settings` is the section list and each section has a way back. Editors open inline under their row, never in a dialog.

| Section | Contents and states |
|---|---|
| Servers | Ordered by priority (move up/down, Shift+arrow keys), each with status (Not tested, Working, Login failed, Can't be reached, Turned off), connections and last test. The inline editor has the server fields, "Test connection" with its result, "Delete server", and a save bar ("Unsaved changes", Discard, Save server). |
| Indexers | Status (Working, Key rejected, Can't be reached) and last search; the editor tests and shows the caps preview. |
| Categories | Name, folder, indexer categories, post-processing as a word; Default always exists. |
| Paths | Incomplete, completed and watch folder, each with free space and whether it is writable. |
| Downloads | Speed limit in MB/s (empty or 0 = no limit), cleanup after success, and the post-processing tools that were found. |
| Login | Choice "User name and password" or "No login"; user name; "New password" and "Repeat the password" (empty keeps the stored password; required when no user is set up yet). See the Login states below. |
| Apps | The values for Sonarr, Radarr, Lidarr or Prowlarr as a "SABnzbd" download client: host, port, SSL, URL base, API key with Copy, category names; "Generate new key" asks first. |
| Form states | Unsaved changes (save bar inside the form, so neither run bar nor toast covers it), saving, saved, field errors next to the field, server errors at the top. Leaving with unsaved changes asks first. |

### Login
| State | What is shown |
|---|---|
| Checking | Blank page until the login mode and the session are known. |
| Idle | First field empty and focused, "Log in" enabled. |
| Logging in | The button reads "Logging in" with a spinner. |
| Wrong user name or password | "That user name or password doesn't match." under the password; the password is cleared. |
| Wrong key | "That API key doesn't match." under the field; the field is cleared. |
| Too many tries | The daemon's text about waiting a minute. |
| Mode `apikey` | Only the key form, with the hint about Settings > Login; no switch button. |
| Daemon unreachable | "Can't reach Downstream."; trying again is up to the user. |

### Settings: Login
| State | What is shown |
|---|---|
| Loading / load failed | Skeleton / "Could not load the login settings" with "Try again". |
| Mode `password` | "User name and password" chosen; the stored user name; "New password" with the hint "Leave empty to keep the current password."; save bar. |
| Mode `apikey` | The lead says that the login still uses the API key until a user is set up. "User name and password" is preselected with empty fields; user name and password are required to save. |
| Mode `off` | "No login" chosen with the warning "Anyone can use Downstream". Choosing "User name and password" needs a user name and a password. |
| Choosing "No login" | The warning appears at once; saving drops the stored user. |
| Field errors | "Enter a user name.", "Choose a password.", "Use at least 8 characters.", "The passwords don't match." next to the field after leaving it or on Save. |
| Saved | "Saved"; this browser stays logged in, every other session ends. The auth info and the login settings are refetched, so "Log out" appears or disappears. |
| Save failed | The daemon's text at the top ("Not saved"). |

### First run
Welcome, Login (fresh install only), News server, Indexer, Done (see flow 1). Each step: idle, testing, test passed, test failed (with reason), saving. The Login step: idle, saving, daemon error at the top (for example "The password must be 8 to 256 characters long.").

### Offline
When the event stream is lost the top bar says "Reconnecting"; after a few seconds without it, "Offline". A banner under the top bar says "Can't reach Downstream. Retrying every few seconds. What you see is from HH:MM and stays read-only until it is back." The page is inert but not dimmed, running work loses its frost colour, the run bar shows "Last seen", and the queue sheet cannot open. Everything refreshes on its own when the daemon is back.

### Global
| Element | States |
|---|---|
| Toasts | Success (closes on its own), error (stays until closed), with an optional action |
| Not found | Simple page with a link to Search |

## Keyboard shortcuts

Shortcuts never fire while typing in a field, except `Esc`. `?` (and Settings › Keyboard shortcuts) shows them all.

| Key | Where | Action |
|---|---|---|
| `/` | anywhere | Go to Search and focus the query field |
| `g` then `s` / `q` / `h` / `,` | anywhere | Go to Search / Queue / History / Settings |
| `p` | anywhere | Pause or resume all downloads |
| `a` | anywhere | Add NZB (file or link) |
| `?` | anywhere | Show shortcuts |
| `Esc` | anywhere | Close the sheet, dialog or menu; leave the search field |
| `j` / `k` | lists | Next / previous result, job, entry or server |
| `Enter` | search results | Grab |
| `Shift+Enter` | search results | Grab into another category |
| `o` | search results | Show sources |
| `Enter` | queue, history, servers | Open the job's details, the entry, or edit the server |
| `Shift+↓` / `Shift+↑` | queue, servers | Move the job or server down / up |
| `x` | queue | Select the job |
| `Space` | queue | Pause or resume the job |
| `r` | history | Retry the failed job |
| `Delete` | queue, history, servers | Delete the job (or the selected jobs), the entry or the server, with confirmation |

All shortcuts have a visible equivalent (a button or menu item); nothing is keyboard-only.

## Open questions

- **Saved searches:** the Search page shows them, but saving one from the UI is not built yet (ROADMAP, Later).
- **File list before grabbing:** showing a release's files would need its NZB, which counts against indexer limits; not built.
