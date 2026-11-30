---
version: 1
slug: "web-src-router-tsx"
primary_target: "web/src/router.tsx"
related_targets: ["web/src/components/AppShell.tsx"]
---

# Downstream web UI (whole app shell)

Scope: every screen in `web/` (Search, Queue with job detail, History, Settings, onboarding, login). Visitor mode: Operate. Flows, states and shortcuts: `docs/ux-flows.md`, which still describes the D1 shell and is updated in D2.

Audience and task: self-hosters who search all indexers at once, grab a release and check on the queue later. Used in the evening at a desk on a large monitor; the phone is for quick checks.

Chosen by the owner on 2026-11-27 over two direction rounds, one layout round and a palette comparison: visual world "Fjordkarte" (dark theme "Fjord", light theme "Papier"), layout "Laufleiste". Owner steers on record: away from the terminal look, nothing of it kept; calm, harmonious, modern, fluid motion; not playful or colourful, not cold or technical, no copy of macOS or Windows; airier than D1; colours towards Nord; Search is a page of its own with room for filters and categories; no detail panel beside the results; smaller corner radii; no AI-generic look.

## Direction contract

THESIS: Downstream is a calm evening workspace where depth replaces frames: surfaces are tonal steps of fjord blue, and anything that is running shows as a stepped band of depth tints. It refuses the category default of a grey admin dashboard with a navigation sidebar, one main card and pastel status pills.

OWN-WORLD: Dark "Fjord": bar #1c222b, page #252c37, raised #303a48, hairline #3b4657; text #eef1f5 and #d3dae4, muted #a3aec0. Frost #86c3d4 is reserved for running work and the one primary button; band steps #557aa3, #7499bd, #86c3d4. States always carry a shape and a word: done #9fc79a, waiting #e6c384, failed #e88f8a. Light "Papier": page #f8f6f1, sunken #ebe6dc, raised #e9e4d9, hairline #d3cbbc, ink #1e2329, accent #2c6c8c. Albert Sans only, tabular numerals, no monospace; sizes 12.5, 13.5, 15, 18 and 26 px. Radii 8 px for surfaces, 6 px for controls, 4 px for small parts. No cards, gradients, glass or glow; one shadow, under the run bar.

STORY: You land in Search, type a query that is the largest text on the page, narrow it with the filter column, grab a release, and watch it appear in the run bar at the bottom, which stays on every page and pulls up into the full queue.

FIRST VIEWPORT: A 48 px bar edge to edge: wordmark at 32 px, a segmented navigation in the centre (Search, Queue with its running count, History, Settings), free space, connection and "Add NZB" ending at 1408 px. Below it the page runs to the edges in two columns divided by one hairline: a 288 px filter column (Category, Resolution, Source, Codec, Size, Indexer, with result counts) and the results column starting at 320 px with a 64 px query field at 26 px type, one line of result facts with the sort control, and the results table (release with parsed attributes, size, age, sources, state or Grab; 56 px rows). Floating over the bottom, 16 px inset, the run bar: pause, state, the current job's name over its depth band starting at 320 px, speed, queue summary, "Open queue".

FORM: World "Fjordkarte", candidate 4 of the re-rolled grounded list; layout "Laufleiste", dealt structure 2 of the layout round; seed:5693d7ba3f77e9ff. Signature move: the stepped depth band for progress, and frost blue meaning "running now" and nothing else. Motion: one authored transition, a grabbed release travelling into the run bar and the queue pulling up from it; everything else is a short ease-out and can be interrupted.

FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance

## Reference

- Approved prototype (2026-11-27): `.impeccable/reference/d2-prototype/` (removed from the tree after D2; it is in tag `v0.0.4`), static HTML with synthetic demo data; `start.html` lists every screen and state in both themes. Built as D2 T1–T9 and checked against a running daemon in T10.
- First sketches of the direction: `.impeccable/reference/d2-fjord.html` (dark) and `.impeccable/reference/d2-papier.html` (light), Search page only, also only in tag `v0.0.4`. The prototype supersedes them where they differ.
- The D1 sketches of the retired terminal look were removed in D2 T10.

## Open

- `DESIGN.md` and its sidecar `.impeccable/design.json` still describe the D1 look. They are rewritten from the built UI in D2 T10b.
- Whether the file list of a release can be shown before grabbing. It needs the NZB, which counts against indexer limits; not built in D2 and not scheduled.

Settled during D2, kept here so they are not reopened: the other screens, the phone layout and the motion are in the prototype; Albert Sans is self-hosted in `web/src/assets/fonts/`; an open job is a column of the Queue page (`/queue/$jobId`) and a finished one an inline panel in History, with no navigation entry of its own; the per-file segment strip is not in D2 (under "Later" in `ROADMAP.md`).
