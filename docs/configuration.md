# Configuration

Servers, indexers, categories and download folders are stored in the database (`data/downstream.db`) and edited in the UI. Only startup settings live in `config.yaml`, which Downstream reads from the working directory if it exists. Copy [config.example.yaml](../config.example.yaml) to start.

| Setting | Environment variable | Default | Meaning |
| --- | --- | --- | --- |
| `listen` | `DOWNSTREAM_LISTEN` | `:8080` | Address of the web UI and API |
| `data_dir` | `DOWNSTREAM_DATA_DIR` | `./data` | Database, API key, default download folders |
| `api_key` | `DOWNSTREAM_API_KEY` | generated in `<data dir>/api_key` | At least 16 characters, no whitespace |
| `log_level` | `DOWNSTREAM_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `trusted_proxies` | `DOWNSTREAM_TRUSTED_PROXIES` | empty | Reverse proxies (IPs or CIDRs) whose `X-Forwarded-Proto` is trusted; see [reverse-proxy.md](reverse-proxy.md). The variable is comma-separated |
| `tools.par2` | `DOWNSTREAM_PAR2` | `par2` on `PATH` | Path of par2 |
| `tools.unrar` | `DOWNSTREAM_UNRAR` | `unrar` on `PATH` | Path of unrar |
| `tools.sevenzip` | `DOWNSTREAM_7Z` | `7z`, then `7zz` on `PATH` | Path of 7-Zip |

- Environment variables win over the file. An empty variable is ignored, so an unset `${VAR}` in a compose file does not wipe a value.
- The flags `--config <path>` and `--data-dir <dir>` win over both. A file given with `--config` must exist; the default `config.yaml` is optional.
- Unknown keys in `config.yaml` are an error, so a typo does not go unnoticed.
- Tools are looked up once at startup. **Settings → Tools** shows what was found. After installing a tool, restart Downstream.

`downstream --version` prints `downstream <version>` and exits. `make build` takes the version from `git describe`.

## Where downloads go

| Folder | Default | What is in it |
| --- | --- | --- |
| Incomplete | `<data dir>/incomplete` | Jobs while they download and post-process, and failed jobs (kept for retry) |
| Completed | `<data dir>/complete` | Finished jobs, in `<category folder>/<job name>` |
| Watch | off | NZB files dropped here are added to the queue |

Change them in **Settings → Paths**. Paths must be absolute. The incomplete folder can only be moved while the queue is empty.

## Login and API key

On a fresh install the setup asks for a user name and a password (at least 8 characters). You can switch the login off later under **Settings → Login**, for example on a trusted network. With the login off, anyone who can reach the port can use Downstream, and the UI shows a banner under the top bar until you turn it back on.

The browser keeps a session cookie for 30 days. Changing the login or the API key logs out every other browser.

**Forgot the password?** The login page has "Log in with the API key instead". On the first start Downstream writes a random key to `data/api_key` (in Docker: `./data/api_key` on the host), unless you set one with `DOWNSTREAM_API_KEY` or `api_key` in `config.yaml`.

Installs from before the login was added keep logging in with the API key until you set up a user under **Settings → Login**. Apps such as Sonarr keep using their keys whatever you choose here.

API clients (scripts, other tools) send the key in the `X-Api-Key` header instead of logging in. `GET /api/health` works without a key. The REST and SSE API is described in [api.md](api.md).
