# Changelog

All notable changes to Downstream are listed here. Versions follow [Semantic Versioning](https://semver.org/); until 1.0, a minor version may change the API or the database in ways that need a note here.

## [0.0.5] - 2026-12-01

Statistics: Settings has a new Statistics page that shows what the instance has done.

### Added

- Settings → Statistics: downloaded bytes over 7 days, 30 days, 90 days, a year or all time, stacked by server; success rate and average download speed; bytes and jobs per category; searches, errors, latency and grabs per indexer; repair rate and average verify, repair and extract times; failed jobs by stage.
- Downstream now counts per server the articles that server did not have, and per indexer every search and every delivered NZB.
- `GET /api/stats` and `DELETE /api/stats` (see `docs/api.md`).
- "Reset statistics" clears all of the above. The used amount of a block account is kept.

### Changed

- Statistics and the per-server usage are kept when you delete history entries, jobs, servers or indexers. Deleting a server no longer removes its usage; the server shows as removed.
- Database migration `0006_stats.sql` adds the statistics tables and fills them from the existing history. Per-server bytes before 0.0.4 and indexer activity before this version were never recorded.

### Known limitations

- Average speed counts the time a download was paused or the daemon was down, so it can read lower than the real speed.

## [0.0.4] - 2026-11-30

Block accounts: a prepaid block at a news provider can be a backup server. Downstream stops using the block before the provider cuts it off.

### Added

- Usage per server. Downstream counts the article bytes it receives from each server and shows today, this month and the total. Deleting jobs or history keeps the counts. Deleting the server removes them.
- A block size and a used amount for each server, in decimal GB or TB (1 GB is 10⁹ bytes, as providers count). Enter both from the provider's account page. Leave the block size at 0 for a normal server.
- Two warnings: `server-quota-low` when less than 10 % of the block is left, and `server-quota-used-up` when none is left.
- A hint when a server with a block rejects the login: it says to top up the block and update the amount in Settings.
- Settings shows the block and what is left. The run bar shows the warnings.

### Changed

- A server whose block is used up stops. Jobs go on with the other servers. Articles that only that server had are reported missing.
- A stopped server starts again when you raise the block size or lower the used amount so that something is left. A passing connection test alone does not start it.
- Database migration `0005_server_usage.sql` adds the block fields and a per-day usage table. Usage from before this version is not counted, so enter the used amount from the provider's page.

### Known limitations

- The usage count is a little below the provider's. Bytes from the last seconds before a crash, 430 replies and unusable bodies are not counted.
- Articles that are already being fetched when a block runs out can still arrive, so a server can go a few articles over its block.

## [0.0.3] - 2026-11-30

Fixes from a review of the whole codebase. Most of them change what happens when a news server, an indexer or a browser does something unusual.

### Added

- Security headers on every response: a Content-Security-Policy that allows only the UI's own origin and blocks framing, `X-Content-Type-Options: nosniff`, and `Referrer-Policy: same-origin`.
- A warning in the log when `unrar` is older than 6.12 or 7-Zip is older than 25.01. Both have link-safety problems that the newer builds fix. Downstream still uses the tool.

### Changed

- The first-run setup always creates a login with a user name and password. It no longer offers "No login". You can switch the login off later under **Settings → Login**. While it is off, the UI shows a banner under the top bar.
- Browser tabs close their event stream while they are hidden and open it again when shown. See "Open tabs and the event stream" in the README.
- An event stream opened with a session cookie ends when that session ends: on logout, when the cookie expires, or when the login or the API key changes.
- Queue events carry a sequence number (`seq`). A large reorder or category rename sends one `queue.changed` event instead of one event per job, so it no longer drops every open stream.

### Fixed

Downloads and the engine:

- A server that answers 411, 423 or 451 for an article has no copy of it. Downstream asks the next server, as it does for 430. Before, it asked the same server again.
- A transient reply such as 503 is retried up to three times in a row on one server. Then that server counts as a miss, and the next server is asked.
- A server that refuses a login with 481 or 482 while other connections are open lowers the connection limit. It no longer fails the whole server. A refusal with no other connection open is still final.
- A file whose whole-file CRC32 does not match counts as damaged. A job without par2 no longer ends as a clean success.
- Three failed resume-state saves in a row pause the queue with a warning. The warning says what to check, and the queue stays paused until you resume it.
- A job folder name that the file system refuses fails that job only. Before, it paused the whole queue, again after every resume.
- NZB files that declare `iso-8859-1`, `windows-1252` or `us-ascii` are accepted.
- Unquoted subjects with a yEnc counter, such as `(1/52)`, are recognised. Their files get par2 hold-back, verify and extraction.

Post-processing:

- A nested archive that fails (broken, wrong password, missing tool, over the ratio limit) is left as a file, with a warning in the job log. Before, it failed the whole job and removed what was already extracted.
- Old-style rar volumes after `.r99` (`.s00`, `.t00` and so on) belong to their set, so cleanup removes them instead of moving them as content.
- A volume group with no first volume gets one warning in the job log. Before, it was skipped without a word.

Search and indexers:

- An HTTP 429 with an indexer error body is a rate limit. Downstream backs off and follows `Retry-After`.
- HTML entities such as `&eacute;` and a bare `&` in an indexer answer no longer fail the whole answer.
- A cached answer is shown during an indexer's rate-limit backoff. A successful caps refresh ends the backoff.
- An apostrophe between two letters or digits is removed, so `grey's` finds `Greys.Anatomy`. Other apostrophes still split words.

API and security:

- Indexer keys that sit in a URL path are no longer logged, and no longer become job names. NZB fetches log the scheme and host only. Job names are cut at `&` or `;`.
- The SABnzbd API reads only the `apikey` field before it checks the key. An unauthenticated request can no longer make Downstream buffer 100 MiB of form fields.
- The first-run setup refuses a login mode of `off`. The UI no longer offers it there.

Web UI:

- The menu focuses its first item only when it opens. During a running search, Enter no longer goes into the wrong category.
- Save buttons ignore a second click while the first is running. A double click in setup creates one server or indexer.
- Moving servers twice before the list refreshes no longer gives two servers the same priority.
- The history no longer misses the newest entry after a job finishes. It refetches only its first page on each finished job, and not on window focus.
- The age and size facets tell `age:<30d` from `age:>30d`.
- Retrying a failed indexer no longer hides the results already on screen.
- A late queue fetch no longer overwrites newer queue events.

## [0.0.2] - 2026-11-29

Hardening for running Downstream in production, mostly behind a reverse proxy and in a container.

### Added

- `trusted_proxies` (or `DOWNSTREAM_TRUSTED_PROXIES`): name your reverse proxy, and its `X-Forwarded-Proto: https` marks the session cookie `Secure`. See "Behind a reverse proxy" in the README.
- The image includes `tzdata`. Set `TZ` (for example `Europe/Berlin`) to get log times in your time zone; the default stays UTC.
- CI runs the tests, the linters and the build on every push and pull request.

### Changed

- The image runs the daemon under `tini`, which reaps orphaned `par2`, `unrar` and `7z` processes instead of leaving them as zombies.

### Fixed

- Slow clients can no longer block logins. A login takes its slot in the attempt limiter only after its request body has been read, login and first-run setup have a deadline for reading the body, and the server has a read timeout.
- On shutdown, long requests are cancelled after a grace period, so the daemon exits cleanly within the container's stop timeout.
- A shutdown that still has stalled connections after its timeout now closes them and exits cleanly.
- A job the engine paused on its own keeps its pause reason after a restart.

## [0.0.1] - 2026-11-28

The first public release. Downstream runs as one container, `ghcr.io/bhuaysan/downstream:0.0.1`, for `linux/amd64` and `linux/arm64`. The image includes `par2`, `unrar` and `7z`.

### Added

- Downloads from several news servers, tried by priority. An article missing on one server (NNTP 430) is fetched from the next, so a backup block account fills the gaps.
- Resume after a restart. Progress is saved every 2 seconds; after a normal stop nothing is downloaded twice.
- Smart par2: recovery volumes are held back and fetched only when a repair needs them.
- Post-processing: par2 verify and repair, rar and 7z extraction (nested archives too), cleanup, and a move into a folder per category.
- Search across every Newznab indexer at once with one query language (`the expanse s02 res:1080p -hevc`), duplicates merged, facets, and results from the other indexers when one fails.
- A SABnzbd-compatible API, so Sonarr, Radarr and Prowlarr can add Downstream as a download client (tested against real containers). Lidarr uses the same calls as Sonarr but is untested.
- Web UI with live updates over server-sent events, light and dark themes, usable on a phone.
- Login with user name and password, or no login on a trusted network. The API key works as a fallback login.
- Watch folder for NZB files, speed limit, history with retry.

### Known limitations

- The Compose example is tested with rootful Docker only. Rootless Docker and Podman map container uids differently; see the README.
- The image has no `HEALTHCHECK`. Use `GET /api/health` from outside if you need one.
- Downstream does not terminate TLS. Put it behind a reverse proxy that serves HTTPS only (see "Behind a reverse proxy" in the README).
- "No login" means anyone who can reach the port can use Downstream.

[0.0.5]: https://github.com/bhuaysan/downstream/releases/tag/v0.0.5
[0.0.4]: https://github.com/bhuaysan/downstream/releases/tag/v0.0.4
[0.0.3]: https://github.com/bhuaysan/downstream/releases/tag/v0.0.3
[0.0.2]: https://github.com/bhuaysan/downstream/releases/tag/v0.0.2
[0.0.1]: https://github.com/bhuaysan/downstream/releases/tag/v0.0.1
