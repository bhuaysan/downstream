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
- The browser logs in once with the API key and gets a session cookie; the key is never stored in the browser.
- Downstream also answers the SABnzbd API, so Sonarr, Radarr, Lidarr and Prowlarr can use it as a download client.

## Brand Commitments
The name is Downstream. No logo has been set.
- Look: the "Fjordkarte" redesign, chosen by the owner on 2026-11-27 and built in D2. It replaced the D1 terminal look completely: none of its colours, fonts, keycap styling or the left rail with one main area carried over.
- Shell: full pages under one 48 px top bar that holds the navigation. Search is a page of its own with a filter column. What is running stays visible on every page in a run bar floating at the bottom, which pulls up into the queue as a sheet. It must not read as a copy of macOS or Windows.
- Colours: the dark theme "Fjord" (blue-grey ground, close to Nord) and the light theme "Papier" (warm paper white with deep fjord blue). Frost blue means "running now" and marks the one primary button; nothing else uses it.
- Feel: calm, harmonious and modern, with short motion that explains what changed (a grabbed release travels into the run bar; the queue pulls up out of it). Not playful or colourful, and not cold or technical.
- Typography carries the calm: Albert Sans only, with tabular numerals and no monospace.
- Scene: evenings at the desk on a large monitor. Dark is the main theme and was designed first; light is a complete alternative.
- Density: airier than the D1 UI, with 56 px rows and larger type. Fewer results per screen is an accepted cost.
- The direction contract is `.impeccable/surfaces/web-src-router-tsx.md`; the design system as built is `DESIGN.md`.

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
