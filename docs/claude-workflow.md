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
8. **Close (main session).** Tick off `ROADMAP.md`, write the merge summary. **You decide on the merge.**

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
| M1 Protocol | APIs, review of NNTP pipelining | tests, implementation | fixtures, test runs |
| M2 Engine | **most of it:** scheduler, failover, resume, concurrency | store repositories, API handlers | test runs |
| M3 Post-processing | state machine, extraction security | tool wrappers | test runs |
| M4 Search | query grammar, ranking, dedupe | Newznab client, parser from the grammar | fixtures from redacted real responses |
| M5 UI | page structure and UX | pages | typecheck, lint |
| M6 Packaging | – | Dockerfile, docs | build check |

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
