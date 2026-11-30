# Downstream

Downstream is a self-hosted Usenet downloader: one Go binary with the web UI built in.

You add your news servers (for example Eweka) and Newznab indexers in the UI. Downstream searches every indexer at once, downloads the NZB you pick, decodes yEnc, repairs with par2 and unpacks rar/7z archives into a folder per category.

## Features

- **Search across all indexers** with one query language: `the expanse s02 res:1080p -hevc`. Results stream in per indexer, duplicates are merged, and facets narrow them down. If one indexer fails or times out, you still get the others' results. Syntax: [docs/search-syntax.md](docs/search-syntax.md).
- **Several news servers with failover.** Servers are tried by priority. An article missing on one server (NNTP 430) is fetched from the next, so a backup block account fills the gaps.
- **Resume.** Progress is saved every 2 seconds. After a normal stop nothing is downloaded twice.
- **Smart par2.** Recovery volumes are held back and fetched only when a repair needs them, and only as many as it needs.
- **Post-processing** with `par2`, `unrar` and `7z`: verify, repair, extract (nested archives too), clean up, move.
- **Categories and folders**, a watch folder for NZB files, a speed limit, a history with retry.
- **Works with Sonarr, Radarr, Lidarr and Prowlarr.** They add Downstream as a "SABnzbd" download client.
- **Live UI.** Queue, history and search update over server-sent events. Works on desktop and phone, light and dark.

## Quick start with Docker

The image is published as `ghcr.io/bhuaysan/downstream` for `linux/amd64` and `linux/arm64`. It contains `par2`, `unrar` and `7z`. Tags: `latest` and each version (`0.0.1`); changes are listed in [CHANGELOG.md](CHANGELOG.md).

```sh
curl -fsSL -o docker-compose.yml https://raw.githubusercontent.com/bhuaysan/downstream/main/docker-compose.example.yml
printf 'DOWNSTREAM_UID=%s\nDOWNSTREAM_GID=%s\n' "$(id -u)" "$(id -g)" >> .env
mkdir -p data downloads
docker compose up -d
```

Then open <http://localhost:8080>. To update, run `docker compose pull` and `docker compose up -d`.

- The container runs as the user and group in `.env`, so `./data` and `./downloads` stay owned by you and you can read the API key and finished downloads directly. Without `.env` it runs as `1000:1000`. `.env` is ignored by git. The `printf` line appends to `.env`; if the file already sets `DOWNSTREAM_UID` or `DOWNSTREAM_GID`, edit those lines instead.
- The volumes carry `:z` so that SELinux (Fedora, RHEL) lets the container write to them; on other systems the flag does nothing.
- The example targets rootful Docker. With rootless Docker or Podman, container uids map to subuids on the host, so set `DOWNSTREAM_UID`/`DOWNSTREAM_GID` to a uid that can write the folders there (for rootless Docker, `0:0` is your own host user). The Compose example has not been tested on rootless engines.
- `/data` holds the database, the API key and, by default, the download folders. Read the key with `cat data/api_key` or `docker compose exec downstream cat /data/api_key`.
- `/downloads` is there for finished downloads you want outside the data folder. Pick for example `/downloads/complete` as the completed folder in **Settings → Paths**.
- To set your own API key instead of a generated one, add `DOWNSTREAM_API_KEY` (at least 16 characters) to the service's `environment`.
- The image sets `DOWNSTREAM_LISTEN=:8080` and `DOWNSTREAM_DATA_DIR=/data`. They win over `listen` and `data_dir` in a `config.yaml` you put in `/data`; the other keys there still apply.

To build the image yourself from a clone, run `make docker`. It tags the image as `downstream:<git version>` and `downstream:latest`; set `image: downstream:latest` in your `docker-compose.yml` to use it. How a release is published is described in [docs/releasing.md](docs/releasing.md).

## Quick start from source

You need:

- Go (the version in [go.mod](go.mod))
- Node.js and pnpm, to build the web UI
- `par2`, `unrar` and `7z` on `PATH`. Without them Downstream still downloads, but the stage that needs a missing tool cannot run.

```sh
make build
./bin/downstream
```

Then open <http://localhost:8080>. Downstream creates `./data` in the working directory.

## First run

1. **Choose a login.** On a fresh install the browser opens the setup. Its first step asks for a user name and a password (at least 8 characters). The first-run setup always sets a password login. You can switch the login off later under **Settings → Login**, for example on a trusted network. With the login off, anyone who can reach the port can use Downstream, and the UI shows a banner under the top bar until you turn it back on.

   The browser keeps a session cookie for 30 days. Changing the login or the API key logs out every other browser.

   **Forgot the password?** The login page has "Log in with the API key instead". On the first start Downstream writes a random key to `data/api_key` (in Docker: `./data/api_key` on the host), unless you set one with `DOWNSTREAM_API_KEY` or `api_key` in `config.yaml`:

   ```sh
   cat data/api_key
   ```

   Installs from before the login was added keep logging in with the API key until you set up a user under **Settings → Login**. Apps such as Sonarr keep using their keys whatever you choose here.

2. **Add a news server.** With no server configured, the UI opens the setup screens. Enter host, port, TLS, user name, password and the number of connections, and press "Test connection".
3. **Add an indexer.** Name, URL and API key. If you paste a URL that contains `apikey=`, the key is moved into its own field. "Test" shows which search types and categories the indexer supports. You can skip this step and add NZB files by hand.

Further servers go into **Settings → Servers**. Give a backup or block account a higher priority number than your main server: lower numbers are tried first.

API clients (scripts, other tools) send the key in the `X-Api-Key` header instead of logging in. `GET /api/health` works without a key. The REST and SSE API is described in [docs/api.md](docs/api.md).

## Block accounts as backup servers

A block account is a prepaid amount of download volume at a news provider, for example 500 GB. Use it as a backup: Downstream asks it only for articles that the main server does not have.

Give the block account a higher priority number than your main server, so it is tried after the main server. Then set two numbers in **Settings → Servers**:

- **Block size.** The size of the block as the provider sells it, for example `500 GB`. Downstream uses decimal sizes, as providers do: 1 GB is 10⁹ bytes.
- **Used amount.** How much of the block is already used, from the provider's account page. Downstream adds what it downloads from this server after that.

Leave the block size at 0 for a normal server.

Downstream's count runs a little below the provider's. It leaves out replies such as "article not found" and the last seconds before a crash. If the provider shows more used, enter the provider's number.

When a block runs low or out:

- **Less than 10 % left.** The run bar shows a `server-quota-low` warning with what is left. Downloads go on as usual.
- **None left.** Downstream stops this server, and the run bar shows `server-quota-used-up`. Jobs go on with your other servers. An article that only the block account had is marked missing.

To top up, buy more volume at the provider. Then raise the block size in Settings, or lower the used amount to the provider's number. The server starts again once something is left. A connection test alone does not restart it.

If the provider rejects the login of a server with a block, the message also says to check whether the block is used up.

## Where downloads go

| Folder | Default | What is in it |
| --- | --- | --- |
| Incomplete | `<data dir>/incomplete` | Jobs while they download and post-process, and failed jobs (kept for retry) |
| Completed | `<data dir>/complete` | Finished jobs, in `<category folder>/<job name>` |
| Watch | off | NZB files dropped here are added to the queue |

Change them in **Settings → Paths**. Paths must be absolute. The incomplete folder can only be moved while the queue is empty.

## Sonarr, Radarr, Lidarr and Prowlarr

Downstream answers the part of the SABnzbd API these apps use, so you add it there as a **SABnzbd** download client. **Settings → Apps** in Downstream shows the values to enter. Host and port there are what your browser uses; an app in the same compose network uses the container name instead:

| Field in the app | Value |
| --- | --- |
| Host, Port | Where Downstream runs, for example `downstream` and `8080` in the same compose network |
| URL Base | empty |
| API Key | the SABnzbd key from that settings page, **not** Downstream's main API key |
| Category | a category that exists in Downstream, written in lower case (`tv`, `movies`) |

- **Category.** Create the category in Downstream first (**Settings → Categories**). An unknown category is refused, and the app's "Test" says "Category does not exist". Leaving the app's category empty puts its downloads into Default.
- **Key.** The SABnzbd key only works for this API: it can add NZBs and list and remove the app's jobs, nothing else. The apps send it in the URL, so a reverse proxy may log it; "Generate new key" on the settings page replaces it, and every connected app then needs the new one.
- **Paths in containers.** The apps get the path of each finished download as Downstream sees it, for example `/downloads/completed/tv/Show.S01E01…`. If the app runs in another container with another mount, add a **Remote Path Mapping** in the app (Settings → Download Clients) from Downstream's completed folder to the path the app sees.
- **Root folder.** Your Sonarr or Radarr library must not be inside Downstream's completed folder, and the other way round; the apps warn about it.
- **Finished downloads.** When the app has imported a download and removes it from the client, it disappears from the app's view but stays in Downstream's **History**, where you can still retry or delete it. Downstream never deletes the completed folder of a download for the app; the app moves or deletes it itself.
- Prowlarr only sends NZBs. Lidarr works like Sonarr. Readarr is no longer maintained and is untested.

The details of what Downstream answers are in [docs/specs/sabnzbd.md](docs/specs/sabnzbd.md).

## Configuration

Servers, indexers, categories and download folders are stored in the database (`data/downstream.db`) and edited in the UI. Only startup settings live in `config.yaml`, which Downstream reads from the working directory if it exists. Copy [config.example.yaml](config.example.yaml) to start.

| Setting | Environment variable | Default | Meaning |
| --- | --- | --- | --- |
| `listen` | `DOWNSTREAM_LISTEN` | `:8080` | Address of the web UI and API |
| `data_dir` | `DOWNSTREAM_DATA_DIR` | `./data` | Database, API key, default download folders |
| `api_key` | `DOWNSTREAM_API_KEY` | generated in `<data dir>/api_key` | At least 16 characters, no whitespace |
| `log_level` | `DOWNSTREAM_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `trusted_proxies` | `DOWNSTREAM_TRUSTED_PROXIES` | empty | Reverse proxies (IPs or CIDRs) whose `X-Forwarded-Proto` is trusted; see [Behind a reverse proxy](#behind-a-reverse-proxy). The variable is comma-separated |
| `tools.par2` | `DOWNSTREAM_PAR2` | `par2` on `PATH` | Path of par2 |
| `tools.unrar` | `DOWNSTREAM_UNRAR` | `unrar` on `PATH` | Path of unrar |
| `tools.sevenzip` | `DOWNSTREAM_7Z` | `7z`, then `7zz` on `PATH` | Path of 7-Zip |

- Environment variables win over the file. An empty variable is ignored, so an unset `${VAR}` in a compose file does not wipe a value.
- The flags `--config <path>` and `--data-dir <dir>` win over both. A file given with `--config` must exist; the default `config.yaml` is optional.
- Unknown keys in `config.yaml` are an error, so a typo does not go unnoticed.
- Tools are looked up once at startup. **Settings → Tools** shows what was found. After installing a tool, restart Downstream.

`downstream --version` prints `downstream <version>` and exits. `make build` takes the version from `git describe`.

## Behind a reverse proxy

Downstream does not terminate TLS. If you put nginx or Caddy in front of it:

- Pass the original `Host` header (`proxy_set_header Host $host;` in nginx; Caddy's `reverse_proxy` does it by default). Downstream blocks writes from other websites. Browsers that send `Sec-Fetch-Site` (current browsers over HTTPS) are checked by that header alone. For browsers that don't send it, Downstream compares `Origin` with `Host`, so with a rewritten `Host` their saves in the UI fail with 403.
- Live updates use server-sent events on `/api/events`. Downstream sends `X-Accel-Buffering: no`, so nginx does not buffer them; with another proxy, make sure it does not buffer that path either.
- Tell Downstream which address the proxy has, so the session cookie gets the `Secure` flag (see below).
- Serve the proxy host over HTTPS only: redirect HTTP to HTTPS and turn on HSTS.

### Secure session cookie

Downstream marks the session cookie `Secure` only when it knows the browser used HTTPS. Behind a proxy it learns that from `X-Forwarded-Proto: https`, and it believes that header only from an address in `trusted_proxies`. Without that setting the cookie is not `Secure`, and a browser would also send it over plain HTTP.

1. Set `trusted_proxies` to the proxy's address as Downstream sees it: the TCP peer of the connection, not the public address of your server. Trust only the proxy. Don't use a wide range like `172.16.0.0/12`: connections to a published port arrive from the Docker bridge's gateway address, so that range would trust every client in your LAN too.

   With Compose, add both to your file and put the proxy and Downstream on a network with a fixed subnet and give the proxy a fixed address:

   ```yaml
   services:
     proxy:
       networks:
         web:
           ipv4_address: 172.30.0.10
     downstream:
       environment:
         DOWNSTREAM_TRUSTED_PROXIES: "172.30.0.10"
       networks: [web]
   networks:
     web:
       ipam:
         config:
           - subnet: 172.30.0.0/24
   ```

   `DOWNSTREAM_TRUSTED_PROXIES` takes a comma-separated list and replaces `trusted_proxies` from `config.yaml`. Trusting the whole subnet (`172.30.0.0/24`) is fine only if Downstream's port is not published, since the subnet also contains its gateway.

2. Have the proxy send `X-Forwarded-Proto: https`. Caddy's `reverse_proxy` does this by default. In nginx:

   ```nginx
   location / {
       proxy_pass http://downstream:8080;
       proxy_set_header Host $host;
       proxy_set_header X-Forwarded-Proto $scheme;
   }
   ```

Downstream reads no other forwarded header. `X-Forwarded-For`, `Forwarded` and `X-Real-IP` are ignored, so the client address, the check against writes from other websites and the limit on login attempts all use the address of the TCP connection, which behind a proxy is the proxy itself. A request from an address outside `trusted_proxies` never gets a `Secure` cookie from the header, whatever it sends. The exact rule is in [docs/api.md](docs/api.md), "Session".

### Open tabs and the event stream

Each open Downstream tab holds one connection for live updates (`/api/events`). Browsers allow six connections to one host over plain HTTP/1.1. With six or more visible tabs or windows, requests wait until a connection closes. A hidden tab closes its connection and opens it again when you show the tab.

Over HTTPS, a reverse proxy can serve the browser over HTTP/2, which does not have that limit. Downstream does not terminate TLS, so the proxy has to provide HTTP/2. See the notes above.

## Time zone

Log times are in UTC unless you set `TZ`. The image includes the time zone database, so set `TZ` to a zone name such as `Europe/Berlin` in the service's `environment`. The Compose example has a commented `TZ` line for this.

## Development

Set up the git hooks once per clone (details in [CLAUDE.md](CLAUDE.md)):

```sh
git config core.hooksPath .githooks
```

| Command | What it does |
| --- | --- |
| `make dev` | Go server with live reload plus the Vite dev server on :5173 |
| `make build` | Web build, then `go build` to `bin/downstream` |
| `make test` | `go test -race ./...` |
| `make lint` | `go vet`, golangci-lint, TypeScript check and ESLint |
| `make web` | Web build only |
| `make docker` | Build the Docker image |
| `make e2e` | End-to-end test against the container (needs Docker and the image from `make docker`) |

During `make dev`, open the Vite server at <http://localhost:5173>. It proxies `/api` to the daemon on :8080. `pnpm -C web dev:mock` runs the UI on mock data at <http://localhost:5181>, without a daemon.

Tests never touch the real network: NNTP is faked with `internal/nntp/nntptest`, Newznab with `httptest`. Tests that need `par2`, `unrar` or `7z` are skipped when the tool is not installed.

## Docs

- [docs/architecture.md](docs/architecture.md): packages, the life of a job, search, API and auth
- [docs/search-syntax.md](docs/search-syntax.md): the query language
- [docs/api.md](docs/api.md): REST and SSE contract
- [docs/postproc.md](docs/postproc.md): verify, repair, extract, clean up, move
- [docs/search.md](docs/search.md): indexers, fan-out, dedupe, ranking
- [DESIGN.md](DESIGN.md): the UI design system
- [ROADMAP.md](ROADMAP.md): what is done and what is next

## License

Downstream is free software under the GNU General Public License, version 3
or (at your option) any later version. See [LICENSE](LICENSE).
