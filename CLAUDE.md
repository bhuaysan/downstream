# Downstream

Downstream is a self-hosted Usenet downloader. It runs as a Go daemon with an embedded React web UI.
- You add news servers (for example Eweka) and Newznab indexers.
- Search runs across all indexers at once and has its own query language.
- The pipeline downloads NZBs, decodes yEnc, repairs with par2 and unpacks rar/7z.

Progress and the task list are in [ROADMAP.md](ROADMAP.md). Read it before you start work and update it as you go.

## Stack
- **Backend:** Go (see `go.mod` for the version). Module name is `downstream`, and it builds one binary called `downstream`.
  - HTTP router: `chi`
  - Database: SQLite via `modernc.org/sqlite`, which is pure Go.
  - Never add a cgo dependency to the `downstream` binary. Check with `go list -deps ./cmd/downstream`. Dev tools pinned with `tool` in `go.mod` (`air`, `goimports`) are not linked into the binary, so their dependencies may use cgo.
  - Config: `gopkg.in/yaml.v3`
  - Logging: `log/slog`
- **Frontend:** React, TypeScript, Vite, TanStack Query and Tailwind, in `web/`. Use **pnpm**, not npm.
  - The production build (`web/dist`) is embedded into the binary by `web/embed.go` with `go:embed` and served by `internal/webui`.
- **External tools:** `par2`, `unrar` and `7z` are called with `os/exec`. Their paths are configurable.
  - Do not write par2 or rar code ourselves.
  - Tests that need one of these tools must call `t.Skip` when it is not on `PATH`.

## Setup (once per clone)
```
git config core.hooksPath .githooks   # pre-commit + commit-msg gates
sudo dnf install golangci-lint par2cmdline   # Fedora; use your distribution's package manager
```
Guardrails that are already enforced, so you do not need to repeat them:
- `.claude/settings.json`: a PostToolUse hook runs `goimports` (and prettier for `web/`, once installed) on every file Claude writes. It also holds the command allow/ask/deny lists.
- `.githooks/pre-commit`: blocks secrets and local config/db files, then runs goimports check, `go vet`, golangci-lint (`.golangci.yml`) and, when Go files are staged, compiles every test and runs `go test -short` for the packages with staged production code (test-only commits do not run tests, so failing tests can be committed first), and web typecheck/lint when `web/` files are staged.
- `.githooks/commit-msg`: enforces Conventional Commits.

Never bypass them with `--no-verify`. If a hook is wrong, fix the hook.

`goimports` is pinned as a Go tool: `go tool goimports -local downstream -w <file>`.

## Commands
Milestone 0 adds these Makefile targets. Use them rather than running the underlying commands yourself.
```
make build      # web build + go build -> bin/downstream
make test       # go test -race ./...
make lint       # go vet + golangci-lint + pnpm -C web typecheck/lint
make dev        # Go server with live reload + Vite dev server (proxy /api)
make web        # pnpm -C web build
```
To run a single Go test: `go test ./internal/yenc -run TestDecode -v`

## Layout
```
cmd/downstream/   entrypoint: flags, wiring, graceful shutdown
internal/config   config.yaml (startup settings only: listen addr, data dir, API key)
internal/store    SQLite, embedded SQL migrations, repositories
internal/nzb      NZB XML parsing -> files/segments model
internal/yenc     yEnc decoder (multi-part, CRC32)
internal/nntp     NNTP client (TLS, AUTHINFO, pipelined BODY), per-server pools
internal/nntp/nntptest  in-process fake NNTP server for tests
internal/engine   queue, scheduler, segment workers, file assembly, speed limit
internal/postproc par2 verify/repair, unrar/7z extract, cleanup, move
internal/indexer  Newznab client (caps, search, tvsearch, movie, NZB fetch)
internal/search   query parser, release-name parser, fan-out, dedupe, ranking, facets
internal/api      REST handlers, SSE (/api/events), auth middleware
internal/webui    serves the embedded UI with SPA fallback
web/              React app; web/embed.go embeds web/dist (keep web/dist/.gitkeep);
                  web/src/api/mock/ = mock API for UI work
DESIGN.md         design system and UI rules (written in D1)
docs/             search-syntax.md, architecture notes
docs/api.md       REST + SSE contract between backend and UI (drafted in D1)
docs/ux-flows.md  user flows and screen states (D1)
docs/specs/       protocol references (NNTP, yEnc, NZB, Newznab, external tools)
```
Dependencies point one way: `api` → `engine` / `search` → `nntp`, `nzb`, `yenc`, `indexer`, `store`. The lower packages never import `api` or `engine`.

## Key design decisions (do not change without asking)
- **Where settings live:**
  - Servers, indexers, categories and paths are stored in **SQLite** and edited in the UI.
  - `config.yaml` holds startup settings only.
- **Server order:** servers are tried by `priority`, lowest number first.
  - If an article is missing (NNTP 430), try the next server. This is how backup block accounts get used.
  - Only mark a segment as failed after every server has missed it.
- **Writing files:** decoded segments go straight to their byte offset (`=ypart begin`) in a pre-allocated file. Never write temporary files per segment.
- **Resume:** finished segments are stored as a bitmap per file in SQLite. A restart after a graceful stop must resume without downloading anything again; after a hard crash, at most the segments since the last checkpoint (every 2 s) are fetched again. File data is fsynced before its bits are saved.
- **Smart par2:** par2 recovery volumes are held back on the first pass. Only fetch as many as the repair needs.
- **Job states:**
  - `queued → downloading → verifying → repairing → extracting → cleaning → completed | failed`
  - A job can also be `paused`.
  - Every state change is saved to the store and published on SSE.
- **Search:**
  - Turn as much of the query as possible into Newznab parameters, and filter the rest locally.
  - If one indexer fails or times out, still return results from the others and report that indexer's error.

## Go conventions
- Pass `context.Context` as the first argument to anything that does I/O or blocks. Respect cancellation; shutdown depends on it.
  - Exception: reading or writing small local files once at startup, before the server runs (for example `config.Load` and `config.LoadOrCreateAPIKey`), does not need a context. File I/O on the download or post-processing path always takes one.
- No package-level mutable state and no `init()` side effects. Pass dependencies in through constructors (`New...(deps)`).
- Define interfaces in the package that uses them, and keep them small.
- Wrap errors with context: `fmt.Errorf("fetch article %s: %w", id, err)`. Use sentinel errors for conditions the caller checks for, such as `nntp.ErrNoSuchArticle`.
- Every goroutine needs a clear owner and a way to stop. Use `errgroup` or a `WaitGroup` together with the context.
- Use `slog` with structured fields. **Never log passwords, API keys or full indexer URLs that include `apikey=`.**
- Use `gofmt` and `goimports`. golangci-lint must report nothing.

## Frontend conventions
- Use TypeScript strict mode. Do not use `any` unless there is a comment explaining why.
- All server state goes through TanStack Query, and the API client lives in `web/src/api/`.
- Live data comes from SSE and updates the query cache. Do not poll.
- Keep components small. Pages go in `web/src/pages/` and shared pieces in `web/src/components/`.
- Once `DESIGN.md` exists, follow it: use its tokens and components instead of ad-hoc colors, spacing or new one-off components. Changes to the design system go through `DESIGN.md` first.
- The real and the mock API client implement the same interface. A UI change that needs new data updates `docs/api.md`, the mock and the real client together.

## Testing
- **Write tests first** for `yenc`, `nzb`, `nntp`, `engine` and `search`. Write the failing test, then the implementation.
- Tests must never use the real network or real Usenet or indexer accounts.
  - Use `nntptest` for NNTP and `httptest` for Newznab.
- Write table-driven tests for parsers (query syntax, release names, yEnc headers, NZB).
- The engine needs an end-to-end test:
  1. Create a random file, encode it as yEnc and serve it from `nntptest`.
  2. Download it with the engine and compare SHA-256 hashes.
  3. Also test failover to a backup server and resuming after a restart.
- Put fixtures in each package's `testdata/` folder.

## Don'ts
- **Never weaken, skip or delete a test to make it pass.** If a test is wrong, say so and explain why before changing it.
- Do not add new dependencies (Go modules or npm packages) without asking first. Prefer the standard library.
- YAGNI: no interfaces, options, config flags or abstractions "for later". Build what the current ROADMAP task needs.
- Do not swallow errors. Either return them wrapped, or handle them and log why it is safe to continue.
- Do not hand-roll protocol details from memory. Check `docs/specs/` and cite the section in a comment where the behaviour is subtle.
- Do not trust input from NZB files, yEnc headers, par2 files, archives or indexers. Sanitize file names, reject path traversal (`..`, absolute paths, symlinks out of the job dir), and cap sizes.
- Never call external tools through a shell. Use `exec.CommandContext(ctx, bin, args...)` with an argument list.
- Do not leave TODOs, dead code or commented-out code in a merged branch. Open items go into ROADMAP.md.
- Do not touch `main` directly, and never `git push` or force-push without the user asking.

## Git workflow
- `main` must always build and pass its tests.
- Use one branch per milestone, named `feat/m<N>-<slug>` (for example `feat/m1-protocol`). The parallel design track uses `feat/d<N>-<slug>`. Small fixes go on `fix/<slug>`.
- Commits use English Conventional Commits (`feat(nntp): pipeline BODY commands`, `test(yenc): ...`, `chore: ...`).
  - Each commit should be small and still build.
- Before merging into `main`, check the following:
  1. `make test` and `make lint` pass.
  2. The milestone's "Done when" items in ROADMAP.md are met and ticked off.
  3. The `code-reviewer` agent (or `/code-review`) has reviewed the branch, and its findings are fixed.
  4. Merge with `git merge --no-ff`.
- Never commit secrets. `config.yaml`, `*.db`, the data folder and `.env` are git-ignored. `config.example.yaml` is the only config template.
- **One writer per checkout.** Parallel sessions or agents that write code each get their own git worktree. Never switch branches in a checkout another session is using.

## Subagents and models
How work is split between the main session and the agents in `.claude/agents/`, and when to use Opus, Sonnet or Haiku, is described in [docs/claude-workflow.md](docs/claude-workflow.md). Follow it for every milestone. In short:
- Opus plans, defines package APIs and reviews. Sonnet writes tests (`test-writer`) and code (`go-implementer`, `web-implementer`) as separate runs. Haiku runs checks (`test-runner`) and makes fixtures.
- Implementers never modify tests. Shared files (`go.mod`, migrations, router, `main.go`, `ROADMAP.md`) are edited only by the main session.

## Language
All code, comments, commit messages and docs are in **English**. Talk to the user in the language they write in.
