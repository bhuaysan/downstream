# Changelog

All notable changes to Downstream are listed here. Versions follow [Semantic Versioning](https://semver.org/); until 1.0, a minor version may change the API or the database in ways that need a note here.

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

[0.0.2]: https://github.com/bhuaysan/downstream/releases/tag/v0.0.2
[0.0.1]: https://github.com/bhuaysan/downstream/releases/tag/v0.0.1
