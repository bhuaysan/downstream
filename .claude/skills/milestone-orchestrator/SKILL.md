---
name: milestone-orchestrator
description: Run a Downstream ROADMAP milestone as an orchestrator. Starts one Claude Code session per task, picks Opus or Sonnet by complexity, reviews each result and merges it into the milestone branch, and writes no code itself. Use when the user asks to continue the roadmap, implement a milestone (M3, M4, ...), or orchestrate work with sessions.
---

# Milestone orchestrator

The orchestrating session **writes no code**. It plans the split, starts the sessions, reviews their reports and diffs, merges their branches, keeps `ROADMAP.md` up to date and makes the decisions. The user has delegated decisions to it, so it does not stop to ask. It pauses only for things that are prohibited or need explicit permission. Talk to the user in the language they write in.

## Setup
1. Read `CLAUDE.md`, `ROADMAP.md` (the milestone and its "Done when"), `docs/claude-workflow.md`, and `git branch -a` / `git worktree list`.
2. Create the milestone branch `feat/m<N>-<slug>` from `main` and check it out in the main checkout. This checkout belongs to the orchestrator: it only merges here.
3. Track the phases with `update_plan`. Before each batch of sessions, call `mark_chapter`.

## Splitting into sessions
- **Phase A (in parallel):** a plan-and-contracts session (Opus) runs `spec-verifier` on the milestone's (verify) items, writes a design note in `docs/`, writes the API stubs, and returns a task breakdown. Tasks that do not depend on the plan, such as carry-overs from the last review, run beside it if they touch different files.
- **Next phases:** take them from the plan session's breakdown. One session per independent task. Run tasks in parallel only if they touch no shared files.
- **Shared files** (`go.mod`, migrations, the API router, `cmd/downstream/main.go`): give each one to exactly one session per phase, and name it in that session's brief.
- **Last phase:** a review session runs `code-reviewer` on `git diff main...feat/m<N>-<slug>`. Its findings go to fix sessions until the verdict is "ready to merge".

## Model and effort
- **Effort is always `medium`**, for every session.
- **Opus:** planning, contracts, concurrency, engine, state machines, security-sensitive parsing or extraction, debugging, review.
- **Sonnet:** tests and implementation against agreed APIs, tool wrappers, store repositories, API handlers, React pages, docs.
- Inside a session, the subagents from `.claude/agents/` follow `docs/claude-workflow.md`: `test-writer` and `go-implementer` run separately, and `test-runner` runs the checks.

## Starting a session
`start_session` with:
- `initiation: "user_asked"`, `context: "fresh"`, `use_worktree: true`, `source_branch: "feat/m<N>-<slug>"`;
- `branch_name: "m<N>-<task>"`, a short `name`, and `effort: "medium"`;
- `model` only for Sonnet; leave it out for Opus.

Write a bold title line and one sentence before each call.

The brief must contain:
- **Task, Read first, Scope** (which files are allowed, and which files other sessions are working on in parallel), **Done when**, and **Report** (a short, structured report).
- These rules:
  - No new dependencies. If one is needed, report it as an open decision.
  - Do not edit `ROADMAP.md`.
  - Never weaken a test. If a test is changed on purpose, explain why.
- Git:
  - Use Conventional Commits; the hooks must pass, never `--no-verify`.
  - At the end, rebase onto the local milestone branch.
  - Do not merge into the milestone branch or `main`, and do not push.
  - Never run `git reset --hard`, `git checkout -- <path>` or `git clean`; use `git reset --keep`.
- `background` (at least 80 characters): the project, the milestone, the orchestrator model, what runs in parallel, and that open questions go into the report.

After the calls, end the turn. Do not poll. The app wakes the orchestrator when a session finishes.

## When a session reports back
1. A report is not proof. Check it:
   - `git log --oneline feat/m<N>-<slug>..<branch>` and `git diff --stat feat/m<N>-<slug>...<branch>`;
   - read the critical parts of the diff;
   - `git diff feat/m<N>-<slug>...<branch> -- '*_test.go'` for tests that were weakened.
2. Run `make test` and `make lint`, or a `test-runner` agent, on the session branch.
3. If it is good, run `git merge --ff-only <branch>` in the main checkout. If it is not a fast-forward, send the session a `SendMessage` to rebase; do not resolve conflicts yourself.
4. If something is missing or wrong, send it back to the **same** session (`SendMessage` to its `local_…` id) with a sharper brief. Do not fix it yourself.
5. Tick `ROADMAP.md` in your own `docs(roadmap): …` commit; this file is all the orchestrator edits.
6. Decide on the session's open decisions, note the reason, and pass them into the next briefs.
7. Start the next phase.

## Stopping review loops
Every fix makes new code reachable, and each review then finds something new. Cap the loop:
- **One whole-branch review** before the merge, plus **one re-review** of its fixes. There is no third round.
- From the re-review on, fix only **blockers**: data loss, security, a job that wrongly ends `completed`, a crash or deadlock, a flaky or failing test.
- Write should-fix items and nits straight into `ROADMAP.md` (the matching milestone, or "Later"). Do not send them to a session.
- Tell every fix session this rule in its brief: report non-blockers instead of fixing them, and start no new review round for them.

## Closing the milestone
- Every "Done when" item in `ROADMAP.md` is met and ticked; `make test` and `make lint` are green; the `code-reviewer` verdict is "ready to merge".
- Merge into `main` with `git merge --no-ff feat/m<N>-<slug>`. Never push.
- Move the milestone's section from `ROADMAP.md` to the end of `docs/roadmap-history.md`, update the status line in `ROADMAP.md`, and offer to archive the finished sessions.
