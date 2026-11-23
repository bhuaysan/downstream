---
version: 1
slug: "web-src-router-tsx"
primary_target: "web/src/router.tsx"
related_targets: ["web/src/components/AppShell.tsx"]
---

# Downstream web UI (whole app shell)

Scope: every screen of the D1 prototype in `web/` (Search, Queue, History, Settings, onboarding, status bar). Visitor mode: Operate. Flows, states and shortcuts: `docs/ux-flows.md`.

Audience and task: self-hosters who search all indexers at once, grab a release and check on the queue later. Desktop first, phone for quick checks. Light and dark are equal; the theme follows the system.

Chosen by the user after five rounds: "Shell Hybrid", variation "Graphite". User steers on record: dark, technical, accent colours, no neon; options must differ clearly; typography mattered; reference: a terminal.

## Direction contract

THESIS: Downstream feels like a well-made modern terminal: the query is a prompt, results read like a command palette, every action shows its key. It refuses the category default of pastel status pills in rounded cards on a grey admin dashboard.

OWN-WORLD: Graphite ground #18181b, panels #202024 and #2a2a30, hairline seams #2f2f35, no shadows, 8 px radius on containers, 4 px on keycaps and tags. Text #e8e8ea, secondary #9b9ba3. Teal #5eb3a8 is the prompt, focus and selection colour and nothing else; amber #e0a85a for query operators and waiting; rose #e07b8c for exclusions and errors; sky #6fa8dc for running stages. Schibsted Grotesk for UI text, Fira Code for release names, numbers, the query and key hints. Light theme mirrors it: #f6f6f4 ground, white panels, teal #23776d.

STORY: You land in the prompt, type a query with operators that colour as you type, see each indexer answer, narrow with facets, press Enter on a row to grab, and read progress in the status line without leaving the page.

FIRST VIEWPORT: Left rail (196 px) with brand and four sections showing their shortcuts. Full-width prompt bar on top with ghost-text completion and an Enter keycap. Under it a one-line indexer status row. Facets in a 200 px column, results as a bordered list of compact rows (release name in mono, tags, size, age), the focused row tinted with its key hint "grab ⏎" on the right. A 34 px status line at the bottom: speed, current stage, jobs, ETA, pause key, free space.

FORM: Shell Hybrid / Graphite, position 2 of the user-pinned terminal round (user pin "Terminal", then "Shell Hybrid", then "Graphite"); seed:9e9bd152f50c1a58. Signature move: keys are part of the UI: every primary action carries its keycap, and the query bar behaves like a prompt with live operator colouring and ghost completion. Motion: one short duration and easing for everything; changes reflow in place with one brief highlight.

FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance

## Reference

Chosen sketch: `.impeccable/reference/r5-graphite.html` (light parity: `.impeccable/reference/r5-light.html`).

## Open

- Tokens, base components and screens are not built yet; they start only when the user says so.
- Fonts: Schibsted Grotesk and Fira Code must be self-hosted in `web/` (font files, no npm package unless the user approves one).
