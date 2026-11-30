# Working on Downstream with Claude Code

How we split work between the main session and subagents, and which model does what. The agent definitions live in `.claude/agents/`.

## Roles of the models

| Model | Role | Use it for |
|---|---|---|
| **Opus 5.5** | Architect and reviewer | Milestone plans, package APIs and contracts, the hard parts (engine concurrency, server failover, resume, smart par2, search ranking), debugging races, every review before a merge |
| **Sonnet 5.5** | Builder | Tests and implementation against agreed APIs, API handlers, store repositories, React pages, spec verification |
| **Haiku 5.5** | High-volume routine | Running tests and linters, summarizing failures, test fixtures, codebase searches |

Main session: use `opusplan` (Opus while planning, Sonnet while executing) for most milestones. Switch the main session to Opus for M2 (engine) and for debugging sessions.

Effort: Opus `high` (`xhigh` for M2 engine work and stubborn bugs), Sonnet `medium` (`high` for test writing), Haiku `low`. Use `max` only when something is stuck.

## The agents

| Agent | Model | Writes | Job |
|---|---|---|---|
| [`test-writer`](../.claude/agents/test-writer.md) | Sonnet, high | `*_test.go`, `testdata/` | Failing table-driven tests from the API stubs and `docs/specs/` |
| [`go-implementer`](../.claude/agents/go-implementer.md) | Sonnet, medium | production Go code | Makes the tests pass. **Never touches tests.** |
| [`web-implementer`](../.claude/agents/web-implementer.md) | Sonnet, medium | `web/` | Pages and components against the typed API client |
| [`test-runner`](../.claude/agents/test-runner.md) | Haiku, low | nothing | Runs checks, returns a compact failure list |
| [`fixture-maker`](../.claude/agents/fixture-maker.md) | Haiku, low | `testdata/` | Small, fake, redacted fixtures |
| [`spec-verifier`](../.claude/agents/spec-verifier.md) | Sonnet, medium | `docs/specs/` | Resolves `(verify)` items against primary sources |
| [`code-reviewer`](../.claude/agents/code-reviewer.md) | Opus, high | nothing | Fresh-context review of the branch diff, ranked findings |

The built-in `Explore` agent is fine for broad code searches.

**Why test-writer and go-implementer are separate:** an agent that writes both tends to bend the tests to fit its code. Kept apart, the tests stay the specification. The reviewer checks `git diff main...HEAD -- '*_test.go'` for any test that changed after it was written.

## Flow for one milestone

1. **Plan (main session, Opus, plan mode).** Read the milestone in `ROADMAP.md` and the relevant `docs/specs/`. Run `spec-verifier` on the `(verify)` items this milestone depends on.
2. **Contracts (main session).** Write the package APIs as stubs with doc comments: types, interfaces, sentinel errors. Add any dependency to `go.mod` now. Commit. **You review the API.**
3. **Fixtures (`fixture-maker`).** Only if tests need non-trivial input files.
4. **Tests (`test-writer`).** One run per package. **You review the tests** — they are the spec from here on.
5. **Implementation (`go-implementer` / `web-implementer`).** One run per package or task.
6. **Checks (`test-runner`).** After each implementation run. Failures go back to the same implementer with the compact report.
7. **Review (`code-reviewer`).** On the whole branch before merge. Findings go back to an implementer; repeat 6–7 until the verdict is "ready to merge".
8. **Close (main session).** Tick off `ROADMAP.md`, move the finished milestone to `docs/roadmap-history.md`, write the merge summary. **You decide on the merge.**

### Example: M1 protocol layer
| Step | Who | Parallel? |
|---|---|---|
| Verify NZB spec link | `spec-verifier` | – |
| Stubs for `nzb`, `yenc`, `nntp`, `nntptest` | main (Opus) | – |
| yEnc vectors, NZB variants | `fixture-maker` | – |
| Tests for `yenc` and for `nzb` | 2× `test-writer` | yes, different packages |
| Implement `yenc` and `nzb` | 2× `go-implementer` | yes, own worktrees |
| `nntptest` fake server, then `nntp` tests, then `nntp` client | `go-implementer`, `test-writer`, `go-implementer` | no, each needs the previous |
| Checks | `test-runner` | after each step |
| Review | `code-reviewer` | – |

### Who does what per milestone
| Milestone | Opus | Sonnet | Haiku |
|---|---|---|---|
| M0 Scaffold | short plan | almost everything | build, lint |
| D1 UI/UX design (parallel to M1–M4) | **UX flows, visual direction, design skills,** API contract, finish review | mock layer, screens, base components | mock fixtures, typecheck, lint, build |
| M1 Protocol | APIs, review of NNTP pipelining | tests, implementation | fixtures, test runs |
| M2 Engine | **most of it:** scheduler, failover, resume, concurrency | store repositories, API handlers | test runs |
| M3 Post-processing | state machine, extraction security | tool wrappers | test runs |
| M4 Search | query grammar, ranking, dedupe | Newznab client, parser from the grammar | fixtures from redacted real responses |
| M5 UI integration | review of API gaps | swap mock for real client, SSE | typecheck, lint |
| M6 Packaging | – | Dockerfile, docs | build check |

## Design track (D1)

D1 is mostly UI and UX work. It runs in its own session and worktree (`feat/d1-ui-design`) while the backend milestones continue, and only touches `web/`, `DESIGN.md`, `docs/ux-flows.md` and `docs/api.md`.

**Skills and agents used**

| Tool | Kind | Used for |
|---|---|---|
| `impeccable` | skill | Visual direction, design system, building and polishing the screens, critique and audit passes |
| `impeccable-finish-reviewer` | agent | Reviewing the finished screens against the agreed direction |
| `impeccable-documenter` | agent | Writing `DESIGN.md` from the finished build |
| `impeccable-asset-producer` | agent | Raster assets (logo, icons, empty-state illustrations), only if the direction calls for them |
| `dataviz` | skill | Speed/throughput chart, queue statistics, any other chart |
| `plain-human-docs` | skill | UI copy: labels, tooltips, empty states, error messages |
| Built-in browser pane | tool | Checking every screen at desktop, tablet and phone width, light and dark |
| `web-implementer`, `fixture-maker`, `test-runner` | agents | Screens to an agreed design, mock data, checks |

Skills load into the session that calls them. Custom subagents without the Skill tool cannot use them. So the design skills and the browser checks run in the **main D1 session** (Opus). `web-implementer` builds screens from a brief that already contains the agreed direction and components.

**Flow**
1. **UX foundations** (main, Opus): user flows, screen inventory with all states, navigation and shortcuts → `docs/ux-flows.md`. **You review.**
2. **Direction** (main, `impeccable`): visual direction and tokens. **You approve the direction** before any screen is built.
3. **Mock layer** (`fixture-maker` for realistic fake data, `web-implementer` for the mock client behind the real client interface).
4. **API contract draft** (main, Opus): `docs/api.md` from the mock layer. Merge this file to `main` early so M2 builds against it.
5. **Base components and screens** (main with `impeccable` for the base components and the first screen; `web-implementer` for the remaining screens following that pattern). One screen per run. Shared components stay with the main session.
6. **Charts** (main, `dataviz`) and **copy** (main, `plain-human-docs`).
7. **Check** (main, browser pane at three widths and both themes; `test-runner` for typecheck, lint and build).
8. **Finish review** (`impeccable-finish-reviewer`, plus a keyboard-only and contrast pass). Fix the findings.
9. **Document** (`impeccable-documenter` → `DESIGN.md`; main finalizes `docs/api.md`).
10. **Review and merge** (`code-reviewer`, then **you approve the prototype** and decide on the merge).

From then on, any UI work (M5 and later) follows `DESIGN.md`.

## Writing a brief

A subagent knows only what you put in its brief. Use this shape:

```
Task: implement internal/yenc so the tests in internal/yenc/*_test.go pass.
Read first: CLAUDE.md, docs/specs/yenc.md, internal/yenc/doc.go (API stubs).
Scope: only internal/yenc/*.go (not tests, not testdata). No new dependencies.
Constraints: decode into the caller's buffer, no allocation per line;
  BenchmarkDecode must exceed 1 GB/s.
Done when: go test -race ./internal/yenc/... and go vet pass.
Report: files changed, test/bench results, any test you think is wrong.
```

### Contract changes during the test-first phase

The pre-commit hook runs the tests of every package with staged production code, except packages that still define `errNotImplemented`: their committed tests fail by design until they are implemented, and changes to their stubs must still be committable. The implementation removes `errNotImplemented`, and from then on the hook runs that package's tests again. Never keep `errNotImplemented` in a merged package.

## Rules for parallel work

- **One writer per checkout.** Two sessions or agents that write must never share one working directory. A branch switch in one moves the other's checkout too. Use a separate git worktree for each parallel writer (`isolation: worktree` for agents, `git worktree add` for sessions).
- **Shared files belong to the main session:** `go.mod`/`go.sum`, store migrations, the API router, `cmd/downstream/main.go`, `ROADMAP.md`. Subagents report what they need there instead of editing.
- **Parallel only for independent packages** (for example `yenc` and `nzb`, or the search parser and a UI page). Everything with a dependency runs in sequence.
- **Parallel runs spend tokens in a burst.** Use them when they save real wall-clock time, not by default.

## Pitfalls

- **Summaries lose detail.** For important code, the reviewer reads the diff itself instead of trusting a report.
- **Haiku does not make design decisions.** If `test-runner` finds a problem, it reports it and stops.
- **Do not fix in the main session what an agent got wrong.** Send the finding back to the agent with a sharper brief, so the main context stays small.
- **When a run goes off the rails, reset and re-brief.** `git restore` or a fresh worktree is cheaper than repairing a wrong approach.
- **One session per milestone.** Start fresh after a merge; `CLAUDE.md`, `ROADMAP.md` and this file carry the state.
