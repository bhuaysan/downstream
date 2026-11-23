# Downstream

Downstream is a self-hosted Usenet downloader: one Go binary with the web UI built in.

You add your news servers (for example Eweka) and Newznab indexers in the UI. Downstream searches every indexer at once, downloads the NZB, decodes yEnc, repairs with par2 and unpacks rar/7z archives.

> **Status:** early development. Only the scaffold (milestone M0) exists: the daemon starts, serves an empty UI shell and answers `GET /api/health`. See [ROADMAP.md](ROADMAP.md) for what comes next.

## Requirements

- Go (version in `go.mod`)
- Node.js and pnpm, to build the web UI
- `par2`, `unrar` and `7z` on `PATH` (needed from milestone M3 on)

## Build and run

```sh
make build
./bin/downstream
```

Then open <http://localhost:8080>.

On the first start Downstream creates `./data` and writes a random API key to `data/api_key`. API clients send it in the `X-Api-Key` header. `/api/health` works without a key.

## Configuration

Startup settings come from `config.yaml` in the working directory, if it exists. Copy [config.example.yaml](config.example.yaml) to start. Every setting can also be set through an environment variable:

| Setting     | Environment variable   | Default  |
| ----------- | ---------------------- | -------- |
| `listen`    | `DOWNSTREAM_LISTEN`    | `:8080`  |
| `data_dir`  | `DOWNSTREAM_DATA_DIR`  | `./data` |
| `api_key`   | `DOWNSTREAM_API_KEY`   | generated |
| `log_level` | `DOWNSTREAM_LOG_LEVEL` | `info`   |

Environment variables win over the file. The flags `--config <path>` and `--data-dir <dir>` win over both.

Servers, indexers, categories and paths are not in `config.yaml`. They are stored in the database and edited in the UI.

## Development

First set up the git hooks once per clone (see [CLAUDE.md](CLAUDE.md)):

```sh
git config core.hooksPath .githooks
```

| Command      | What it does                                                |
| ------------ | ----------------------------------------------------------- |
| `make dev`   | Go server with live reload plus the Vite dev server on :5173 |
| `make build` | Web build, then `go build` to `bin/downstream`               |
| `make test`  | `go test -race ./...`                                        |
| `make lint`  | `go vet`, golangci-lint, TypeScript check and ESLint          |
| `make web`   | Web build only                                               |

During `make dev`, open the Vite server at <http://localhost:5173>. It proxies `/api` to the daemon on :8080.
