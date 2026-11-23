# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users
One person or a small household who self-host Downstream on a home server or NAS. They know what Usenet, news servers, indexers and NZBs are. Many are comfortable with a query language; some only type a title. They come to the UI to find something and grab it, then check later whether it finished. Mostly on a desktop browser; on the phone only for a quick look (is it done, pause, retry).

## Product Purpose
A self-hosted Usenet downloader: add news servers and Newznab indexers, search all indexers at once, and download, repair (par2) and unpack releases without other tools in front of it. Success means: a search returns good results from every indexer that answers, one click queues the right release, and it ends up unpacked in the right folder without the user having to look after it.

## Positioning
Search is built in. Downstream searches every configured indexer at the same time with its own query language (`res:1080p`, `-hevc`, `size:<8GB`, `s02e03`, ...), dedupes and ranks the results, and grabs straight into its own queue. SABnzbd and NZBGet are download clients that need another tool (an *arr app or a meta-indexer) in front of them for search.

## Operating Context
- Runs as one Go binary with the web UI embedded; reached in a browser on the local network.
- Settings that change at runtime (servers, indexers, categories, paths) are edited in the UI; startup settings live in `config.yaml`.
- Downloads run unattended for minutes to hours; the user checks in rather than watching.
- NZBs also arrive without the UI: dropped files, pasted URLs, a watch folder.
- User flows, screens, states and keyboard shortcuts: `docs/ux-flows.md`.

## Capabilities and Constraints
- Job states: queued, downloading, verifying, repairing, extracting, cleaning, completed, failed; plus paused.
- Servers are tried by priority; missing articles fall through to backup servers.
- If one indexer fails or times out, search still shows the others' results and reports the error.
- Live updates come from SSE; the UI never polls.
- Stack: React, TypeScript, Vite, Tailwind, TanStack Query in `web/`, pnpm. New npm dependencies need the owner's approval.
- Undecided: how the browser gets the API key (M5).

## Brand Commitments
The name is Downstream. No logo has been set.
- Visual reference chosen by the owner (2026-11-23): a modern terminal. Dark by feel, technical, with clear accent colours; no neon. Light and dark themes stay equal and follow the system.
- The chosen direction and its contract live in `.impeccable/surfaces/web-src-router-tsx.md`.

## Evidence on Hand
No users, screenshots, testimonials or benchmarks exist. Do not invent any.

## Product Principles
- Search first: the query is the main way in, and the query text is always the full truth of what is being searched.
- Unattended by default: the queue runs on its own; the UI reports, it does not demand attention.
- Say what happened, what Downstream already did, and what you can do: every error is actionable.
- Partial is normal: one failing indexer or server never blanks the screen.
- Plain words, power underneath: nothing needs the docs to understand, and the query language and shortcuts are there for those who want them.

## Accessibility & Inclusion
Full keyboard navigation with visible focus, WCAG AA contrast in light and dark, `prefers-reduced-motion` respected.
