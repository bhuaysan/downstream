<div align="center">

<img src="web/public/favicon.svg" width="96" height="96" alt="Downstream logo">

# Downstream

**A self-hosted Usenet downloader.**<br>
One binary, web UI included.

[![Release](https://img.shields.io/github/v/release/bhuaysan/downstream)](https://github.com/bhuaysan/downstream/releases)
[![License](https://img.shields.io/github/license/bhuaysan/downstream)](LICENSE)
[![Docker](https://img.shields.io/badge/ghcr.io-bhuaysan%2Fdownstream-blue)](https://github.com/bhuaysan/downstream/pkgs/container/downstream)

</div>

---

## What it does

Add your news servers and indexers. Search all indexers at once, pick a release, and Downstream does the rest:

**download → decode → verify → repair → unpack → move**

## Features

| Feature | What you get |
|---|---|
| **One search** | Query all indexers together: `the expanse s02 res:1080p -hevc`. Duplicates are merged. A failing indexer never blocks the others. |
| **Server failover** | Servers are tried by priority. A missing article is fetched from the next one. |
| **Block accounts** | Use a prepaid block as backup. Downstream stops it before it runs dry. |
| **Resume** | Progress is saved every 2 s. A normal restart downloads nothing twice. |
| **Smart par2** | Repair volumes are fetched only when needed, and only as many as needed. |
| **Post-processing** | `par2`, `unrar` and `7z`: verify, repair, extract, clean up. |
| **Arr apps** | Sonarr, Radarr, Lidarr and Prowlarr use Downstream as a "SABnzbd" download client. |
| **Statistics** | Downloads, speed and usage per server. |
| **Live UI** | Updates instantly. Works on desktop and phone, light and dark. |

## Quick start

### Docker

Images for `linux/amd64` and `linux/arm64` include `par2`, `unrar` and `7z`.

```sh
curl -fsSL -o docker-compose.yml https://raw.githubusercontent.com/bhuaysan/downstream/main/docker-compose.example.yml
printf 'DOWNSTREAM_UID=%s\nDOWNSTREAM_GID=%s\n' "$(id -u)" "$(id -g)" >> .env
mkdir -p data downloads
docker compose up -d
```

Open <http://localhost:8080>.
Update with `docker compose pull && docker compose up -d`.

More on volumes, SELinux and rootless engines: [docs/docker.md](docs/docker.md).

### From source

You need Go (version in [go.mod](go.mod)), Node.js with pnpm, and `par2`, `unrar`, `7z` on your `PATH`. Without them Downstream still downloads, but the stage that needs a missing tool cannot run.

```sh
make build
./bin/downstream
```

Open <http://localhost:8080>. Data goes to `./data`.

## First run

1. **Create a login.** The setup asks for a user name and a password.
2. **Add a news server.** Host, port, TLS, login, connections. Press *Test connection*.
3. **Add an indexer.** Name, URL, API key. Or skip it and add NZB files by hand.

Give backup servers a *higher* priority number. Lower numbers are tried first.

> **Forgot the password?** Log in with the API key instead.
> It is in `data/api_key`.

## Connect Sonarr, Radarr, Lidarr, Prowlarr

Add a **SABnzbd** download client in the app. **Settings → Apps** shows the values.

| Field | Value |
|---|---|
| Host, Port | Where Downstream runs |
| URL Base | empty |
| API Key | the SABnzbd key from that page, not the main API key |
| Category | a category that exists in Downstream, lower case |

Details and path mapping: [docs/arr-apps.md](docs/arr-apps.md).

## Configuration

Servers, indexers, categories and folders live in the UI.
`config.yaml` holds startup settings only. Start from [config.example.yaml](config.example.yaml).

| Setting | Environment variable | Default |
|---|---|---|
| `listen` | `DOWNSTREAM_LISTEN` | `:8080` |
| `data_dir` | `DOWNSTREAM_DATA_DIR` | `./data` |
| `api_key` | `DOWNSTREAM_API_KEY` | generated in `data/api_key` |
| `log_level` | `DOWNSTREAM_LOG_LEVEL` | `info` |

All settings and download folders: [docs/configuration.md](docs/configuration.md).
Reverse proxy and HTTPS: [docs/reverse-proxy.md](docs/reverse-proxy.md).

## Documentation

- [Search syntax](docs/search-syntax.md)
- [Backup servers and block accounts](docs/backup-servers.md)
- [Docker](docs/docker.md)
- [Configuration](docs/configuration.md)
- [Reverse proxy](docs/reverse-proxy.md)
- [Sonarr, Radarr, Lidarr, Prowlarr](docs/arr-apps.md)
- [REST and SSE API](docs/api.md)
- [Architecture](docs/architecture.md)
- [Changelog](CHANGELOG.md) and [roadmap](ROADMAP.md)

## Development

```sh
make dev     # Go server with live reload + Vite dev server
make test    # Go tests with the race detector
make lint    # vet, golangci-lint, web typecheck and lint
```

Stack: Go, SQLite (pure Go, no cgo), chi, React, TypeScript, Vite, Tailwind.
Tests never touch the real network. Set up the git hooks once with `git config core.hooksPath .githooks`. More in [CLAUDE.md](CLAUDE.md).

## License

Free software under the GNU General Public License, version 3 or (at your option) any later version. See [LICENSE](LICENSE).
