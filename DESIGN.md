---
name: Downstream
description: Self-hosted Usenet downloader whose web UI works like a well-made modern terminal.
colors:
  bg: "#f6f6f4"
  surface: "#ffffff"
  raised: "#efefec"
  line: "#dadad6"
  line-strong: "#b9b9b3"
  control: "#8f8f88"
  fg: "#1d1d20"
  muted: "#5c5c64"
  subtle: "#69696f"
  accent: "#23776d"
  on-accent: "#ffffff"
  ok: "#3b7a37"
  info: "#2c6aa3"
  warn: "#9a5f17"
  danger: "#b23f57"
  bg-dark: "#18181b"
  surface-dark: "#202024"
  raised-dark: "#2a2a30"
  line-dark: "#2f2f35"
  line-strong-dark: "#45454d"
  control-dark: "#707079"
  fg-dark: "#e8e8ea"
  muted-dark: "#9b9ba3"
  subtle-dark: "#93939b"
  accent-dark: "#5eb3a8"
  on-accent-dark: "#0f1f1d"
  ok-dark: "#86c07f"
  info-dark: "#6fa8dc"
  warn-dark: "#e0a85a"
  danger-dark: "#e07b8c"
typography:
  title:
    fontFamily: "Schibsted Grotesk, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.5rem"
    fontWeight: 500
    lineHeight: "2rem"
  headline:
    fontFamily: "Schibsted Grotesk, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.25rem"
    fontWeight: 500
    lineHeight: "1.75rem"
  heading:
    fontFamily: "Schibsted Grotesk, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1rem"
    fontWeight: 500
    lineHeight: "1.5rem"
  body:
    fontFamily: "Schibsted Grotesk, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: "1.375rem"
  body-sm:
    fontFamily: "Schibsted Grotesk, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.8125rem"
    fontWeight: 400
    lineHeight: "1.25rem"
  label:
    fontFamily: "Schibsted Grotesk, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.75rem"
    fontWeight: 400
    lineHeight: "1.125rem"
  caption:
    fontFamily: "Schibsted Grotesk, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.6875rem"
    fontWeight: 500
    lineHeight: "1rem"
  mono:
    fontFamily: "Fira Code, ui-monospace, SFMono-Regular, monospace"
    fontSize: "0.75rem"
    fontWeight: 400
    lineHeight: "1.125rem"
    fontFeature: "\"liga\" 0, \"tnum\" 1"
  prompt:
    fontFamily: "Fira Code, ui-monospace, SFMono-Regular, monospace"
    fontSize: "15px"
    fontWeight: 400
    lineHeight: "46px"
rounded:
  sm: "4px"
  md: "6px"
  lg: "8px"
  full: "9999px"
spacing:
  "1": "4px"
  "2": "8px"
  "3": "12px"
  "4": "16px"
  "5": "20px"
  "6": "24px"
components:
  button-primary:
    backgroundColor: "{colors.accent}"
    textColor: "{colors.on-accent}"
    rounded: "{rounded.md}"
    padding: "0 14px"
    height: "36px"
  button-primary-sm:
    backgroundColor: "{colors.accent}"
    textColor: "{colors.on-accent}"
    rounded: "{rounded.md}"
    padding: "0 10px"
    height: "28px"
  button-secondary:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.fg}"
    rounded: "{rounded.md}"
    padding: "0 14px"
    height: "36px"
  button-secondary-hover:
    backgroundColor: "{colors.raised}"
  button-ghost:
    textColor: "{colors.muted}"
    rounded: "{rounded.md}"
    padding: "0 14px"
    height: "36px"
  button-ghost-hover:
    backgroundColor: "{colors.raised}"
    textColor: "{colors.fg}"
  button-danger:
    textColor: "{colors.danger}"
    rounded: "{rounded.md}"
    padding: "0 14px"
    height: "36px"
  input:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.fg}"
    typography: "{typography.body}"
    rounded: "{rounded.md}"
    padding: "0 12px"
    height: "36px"
  query-bar:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.fg}"
    typography: "{typography.prompt}"
    rounded: "{rounded.lg}"
    padding: "0 8px 0 16px"
    height: "48px"
  kbd:
    textColor: "{colors.muted}"
    typography: "{typography.caption}"
    rounded: "{rounded.sm}"
    padding: "0 4px"
    height: "20px"
  badge:
    textColor: "{colors.muted}"
    typography: "{typography.caption}"
    rounded: "{rounded.sm}"
    padding: "0 6px"
    height: "20px"
  table-row:
    height: "36px"
    padding: "0 12px"
  table-row-selected:
    backgroundColor: "{colors.raised}"
  nav-item:
    textColor: "{colors.muted}"
    typography: "{typography.body}"
    rounded: "{rounded.md}"
    padding: "6px 10px"
  nav-item-active:
    backgroundColor: "{colors.raised}"
    textColor: "{colors.fg}"
  container:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.lg}"
  status-line:
    backgroundColor: "{colors.bg}"
    textColor: "{colors.muted}"
    typography: "{typography.mono}"
    height: "34px"
    padding: "0 24px"
---

# Design System: Downstream

## 1. Overview

**Creative North Star: "The Well-Made Terminal"**

Downstream looks and behaves like a good modern terminal. The query is a prompt, search results read like a command palette, and every action shows its key. Surfaces are graphite (or warm paper in light mode), separated by hairline seams instead of shadows. Colour is rare and always means something: teal is where you are, and four status colours say what the pipeline is doing.

The UI is dense and quiet because downloads run unattended. People come to find something, grab it and leave; the status line tells them how it is going without a visit to the queue. Light and dark are equal citizens and follow the system; the theme toggle only overrides it.

This system rejects the category default: **pastel status pills in rounded cards on a grey admin dashboard.** It also rejects neon, glow and anything that looks like a gaming rig.

The screens, states, flows and shortcuts are specified in [docs/ux-flows.md](docs/ux-flows.md). The living component gallery is the `/design` route (`web/src/pages/DesignPage.tsx`). This file is the rulebook for both.

**Key Characteristics:**
- Two faces: Schibsted Grotesk for UI words, Fira Code for release names, numbers, the query and key hints.
- Flat. Tonal layers (bg, surface, raised) and 1px seams; shadows only on floating overlays.
- One accent (teal) with a short, closed list of jobs.
- Keys are part of the UI: keycaps on actions, shortcuts in the rail, "grab ⏎" on the focused row.
- Dense rows (36px), 14px body text, one motion curve.

### Changes go through DESIGN.md first

Use the tokens and components below; do not add ad-hoc colours, spacing, radii, shadows or one-off components. If a screen needs something the system lacks, change this file first (and `web/src/index.css` or `web/src/components/ui/`), add it to `/design`, then use it. The tokens live in `web/src/index.css` as `--c-*` variables, exposed to Tailwind as `bg-surface`, `text-muted`, `border-control` and so on. Tailwind's default colour palette is switched off (`--color-*: initial`), so `bg-blue-500` does not exist on purpose.

### Layout

- **Shell.** A 196px left rail (brand, four sections with their g-shortcuts, `?` shortcuts, theme toggle) from `md` up. Main content scrolls. The 34px status line sits at the bottom on every screen except the first-run setup (`/welcome`), which is full screen.
- **Page padding.** 16px sides on phones, 24px from `md` (`px-4 md:px-6`), 20px top and bottom, 16px gap between page blocks (`gap-4`). Settings uses 20px gaps.
- **Spacing scale.** Tailwind's 4px steps. Common values: 4 and 6px inside controls, 8 and 12px between related items, 16 and 20px between blocks, 24px page sides.
- **Fixed sizes.** Table row 36px, table header 32px, button 36px (`md`) or 28px (`sm`), input and select 36px, query bar 48px, keycap and badge 20px, status line 34px, dialog width up to 520px, drawer width up to 560px, toast width up to 380px.
- **Pages have an h1.** Search, Queue, History and Settings carry a visually hidden h1; first-run steps show theirs at title size.

### Responsive rules

Breakpoints are Tailwind's defaults: `sm` 640px, `md` 768px, `lg` 1024px, `xl` 1280px, `2xl` 1536px. Desktop first, phone for quick checks.

- **Navigation.** Left rail from `md`. Below `md` a four-tab bottom bar (icon plus label, active tab in teal) sits under the status line.
- **Release names wrap at dots below the truncate breakpoint.** Release names have no spaces. Render them with `breakName()` (`web/src/lib/breakName.tsx`), which inserts `<wbr>` after `.`, `-` and `_`, plus `[overflow-wrap:anywhere]` as a fallback. Above the breakpoint the cell truncates on one line and hides the `<wbr>` (`[&_wbr]:hidden`), with the full name in `title`. Search truncates from `sm`; Queue and History from `lg`.
- **State goes under the name below `lg`.** Queue and History drop the State column below `lg` and show the status dot and label on a second line under the name, next to the progress bar. The progress column itself appears from `xl`.
- **Columns drop by priority.** Search: Tags from `xl`, Age from `sm`, Seen-at from `2xl`; Release, Size and Grab always. Never add horizontal scroll to a list to keep a column.
- **File names middle-truncate** so the part or volume suffix (`.part07.rar`, `.vol031+32.par2`) stays visible: the last 16 characters never truncate.
- **Toasts** sit bottom right, above the status line from `md` (`bottom-12`) and above the status line and tab bar on phones (`bottom-24`).
- **Drawers** are full screen on phones and up to 560px wide from `sm`.
- **Status line** hides its less important items as the screen narrows: sparkline and queue summary from `sm`, speed limit from `md`, free space from `lg`.
- **Open item, not built:** an icon-only rail between `md` and `lg` so Search keeps its Tags column on tablets. Tracked in ROADMAP.md; do not improvise it in a screen.

### Motion

One duration and one curve for everything: 160ms, `cubic-bezier(0.16, 1, 0.3, 1)` (Tailwind's default transition, also `ease-out`). Changes reflow in place; a changed queue row flashes once in the selection tint (900ms, `animate-flash`). Skeletons shimmer (1.4s linear). Progress bars ease their width over 500ms. No entrance choreography, no bounce, no parallax.

`prefers-reduced-motion: reduce` is handled once, globally, in `index.css`: every animation and transition drops to 0.01ms. Do not add per-component motion checks and do not opt out of the global rule.

### Accessibility

- **Contrast.** Every text token (`fg`, `muted`, `subtle`, `accent`, `ok`, `info`, `warn`, `danger`) passes WCAG AA, 4.5:1, on `bg`, `surface` and `raised` in both themes. The tightest pair is light `warn` and `ok` on `raised` at 4.53:1. `on-accent` on `accent` is 5.3:1 light, 6.9:1 dark.
- **Focus.** A visible 2px teal outline with 2px offset on every `:focus-visible` element (global rule). Form controls swap it for a teal border plus a 2px teal ring at 25%. Never remove focus styles without a replacement.
- **Keyboard.** Lists use one model: `j`/`k` move, `Enter` opens or grabs, `Space` pauses or resumes, `x` selects, `Del` deletes, `Esc` closes. Menus use arrow keys, `Enter` and `Esc`. The full map is in [docs/ux-flows.md](docs/ux-flows.md) and in the `?` dialog.
- **Live regions.** Toasts render into an always-mounted `aria-live="polite"` region; error toasts are `role="alert"`. Blocking banners (offline, disk full, no server) are `role="alert"`; informational banners are `role="status"`.
- **Colour is never alone.** Every status dot sits next to a text label, and the dot shapes differ: filled circle for ok and running, dashed ring for waiting, filled square for failed, empty ring for idle. Badges always carry a word.
- **Charts** have a text summary as `aria-label`, keyboard reading (arrow keys, Home, End) and a polite live region for the reading.

## 2. Colors

A graphite (or paper) ground with one teal accent and four status colours, each with a single job.

### Token table

| Token | Light | Dark | Role |
|---|---|---|---|
| `bg` | #f6f6f4 | #18181b | App ground, status line |
| `surface` | #ffffff | #202024 | Panels, tables, inputs, dialogs, menus, toasts |
| `raised` | #efefec | #2a2a30 | Hover, selected row, active nav, tooltip, progress track |
| `line` | #dadad6 | #2f2f35 | Hairline seams, row dividers, chart grid (decorative) |
| `line-strong` | #b9b9b3 | #45454d | Overlay borders, badges, keycaps, secondary button border (decorative) |
| `control` | #8f8f88 | #707079 | Form control borders: input, select, query bar, switch off (3:1) |
| `fg` | #1d1d20 | #e8e8ea | Primary text |
| `muted` | #5c5c64 | #9b9ba3 | Secondary text, numbers in tables, inactive nav |
| `subtle` | #69696f | #93939b | Hints, placeholders, key hints in the rail, axis labels |
| `accent` | #23776d | #5eb3a8 | Teal: prompt, focus, selection, active nav, primary button, brand `~/` |
| `on-accent` | #ffffff | #0f1f1d | Text and icons on solid teal |
| `ok` | #3b7a37 | #86c07f | Done, healthy, connected |
| `info` | #2c6aa3 | #6fa8dc | Running: downloading and post-processing, speed chart, sparkline |
| `warn` | #9a5f17 | #e0a85a | Waiting, paused, warnings, query operators |
| `danger` | #b23f57 | #e07b8c | Failed, timeouts, errors, query exclusions |
| `selection` | teal at 22% | teal at 30% | Text selection and the row flash |

### Primary
- **Prompt Teal** (light #23776d, dark #5eb3a8): the only accent. It marks where you are and what you will act on: the query prompt (`~/`, caret, focused border), the focus ring, selection (checked rows, chosen filter or mode, selection bar border), the active tab on phones, the primary button, and the brand `~/`. Nothing else.

### Status
- **Done Green** (`ok`): completed jobs, healthy servers, the connection dot, successful tests.
- **Running Sky** (`info`): jobs that are downloading, verifying, repairing, extracting or cleaning up; their progress bars; the current stage in the status line; the speed chart and sparkline; the "Queued" mark on a search result already in the queue.
- **Waiting Amber** (`warn`): paused jobs and the paused queue, jobs held by a queue pause, the reconnecting dot (dashed; the first connect shows a plain `line-strong` ring), non-blocking warnings (disk low, login failed, missing articles), query operators.
- **Failure Rose** (`danger`): failed jobs, indexer errors and timeouts, form errors, blocking problems (offline, disk full, no server), query exclusions, the danger button.

Queued jobs are not "waiting" in colour: they use the neutral idle ring and a muted progress bar, because nothing is wrong and nothing is running.

### Neutral
- **Graphite / Paper ground** (`bg`), **Panel** (`surface`) and **Raised Panel** (`raised`): three tonal steps that carry all depth.
- **Seam** (`line`) and **Strong Seam** (`line-strong`): decorative borders. They are not meant to meet 3:1 and must not be the only edge of a control.
- **Control Edge** (`control`): the 3:1 border for anything you type into or toggle. It meets 3:1 on `bg` and `surface`, not on `raised` (about 2.9:1), so do not place form controls on a raised panel.
- **Ink** (`fg`), **Pencil** (`muted`), **Hint** (`subtle`): three text steps, all AA.

### Named Rules
**The Short List Rule.** Teal does exactly six jobs: prompt (the `›` glyph and the episode token in the query), focus (the focus ring and the drop target while a file is dragged over the window), selection, active navigation, primary button, brand `~/`. A seventh use needs a change to this file first.

**The Words Stay Ink Rule.** Text never takes a status colour, except short status labels ("paused", "downloading"), status and error messages, and query token colouring. Body copy, names and numbers stay `fg`, `muted` or `subtle`.

**The Tint, Not Pill Rule.** Status surfaces are a 10% tint of the status colour with a 40% border (`bg-warn/10 border-warn/40`). Never a solid status fill behind text, never a pastel pill.

## 3. Typography

**UI Font:** Schibsted Grotesk (with ui-sans-serif, system-ui)
**Data/Mono Font:** Fira Code (with ui-monospace, SFMono-Regular)

**Character:** A sturdy grotesk for words and a clear coding mono for anything a machine produced or a person types as syntax. Both are self-hosted variable fonts in `web/src/assets/fonts/` (SIL OFL); no font CDN.

### Hierarchy
The scale is tuned for a dense app with 14px body text. Use the Tailwind names in brackets.

- **Title** (500, 24px/32px, `text-xl`): first-run step headings. Use `text-balance`.
- **Headline** (500, 20px/28px, `text-lg`): Settings section headings.
- **Heading** (500, 16px/24px, `text-md`): dialog and drawer titles, empty-state titles, gallery section heads.
- **Body** (400, 14px/22px, `text-base`): default text, nav items, inputs, `md` buttons.
- **Body small** (400 or 500, 13px/20px, `text-sm`): table cells, field labels (500), banners, toasts, menu items, `sm` buttons, chart title (500).
- **Label** (400, 12px/18px, `text-xs`): hints, field notes and errors, table headers (500, `muted`), secondary lines in rows.
- **Caption** (500, 11px/16px, `text-2xs`): badges, keycaps, tab-bar labels, axis ticks.
- **Mono** (Fira Code, 12px/18px, `font-mono text-xs`): release and file names, sizes, ages, speeds, counts, the status line, key hints. Ligatures off and tabular numbers on (global rule for `code`, `kbd`, `samp`, `.font-mono`).
- **Prompt** (Fira Code, 15px/46px): the query bar text and the brand `~/downstream` only.

Weights in use: 400 and 500. Bold (600+) is not part of the system.

### Named Rules
**The Machine Text Rule.** If a machine produced it or the user types it as syntax (release names, file names, numbers, the query, keys), it is Fira Code. Everything a person reads as language is Schibsted Grotesk.

**The No Kicker Rule.** No uppercase eyebrows, letter-spaced labels or section kickers above headings. A heading is enough.

## 4. Elevation

Flat by default. Depth comes from tonal layers (`bg` → `surface` → `raised`) and 1px seams, never from shadows on surfaces, cards, tables, panels or buttons.

### Shadow Vocabulary
The one exception is floating overlays. A same-tone overlay on graphite reads poorly without a soft edge, so these keep a soft shadow:

- **Dialog** (`box-shadow: 0 24px 64px -16px rgb(0 0 0 / 0.5)`): centred dialogs, over a `bg-black/50` backdrop. The drawer variant has no shadow; it uses a left border and the backdrop.
- **Menu** (`box-shadow: 0 12px 32px -12px rgb(0 0 0 / 0.45)`): dropdown menus.
- **Toast** (`box-shadow: 0 8px 24px -8px rgb(0 0 0 / 0.35)`): toasts.
- **Tooltip** (Tailwind `shadow-sm`): the chart tooltip.

### Named Rules
**The Only Floaters Rule.** A shadow means "this floats above the page and will go away". If it does not float (a card, a banner, a selected row, a button), it has no shadow. If a surface needs to stand out, give it `raised` or a border.

## 5. Components

All base components are in `web/src/components/ui/` and shown on `/design`. Use them; do not restyle them per screen.

### Buttons (`Button`)
Character: compact and plain, with the key beside the label.
- **Shape:** gently rounded (6px, `rounded-md`), 1px border, 500 weight. Sizes `md` (36px, 14px text, 16px icon) and `sm` (28px, 13px text, 14px icon).
- **Primary:** solid teal with `on-accent` text; hover brightens (`brightness-110`). **One primary per view.** A drawer or dialog counts as its own view.
- **Secondary (default):** `surface` with a `line-strong` border, `raised` on hover.
- **Ghost:** no fill, `muted` text, `raised` and `fg` on hover. For toolbars and row actions.
- **Danger:** outlined in rose at 50%, rose text, 10% rose fill on hover. For delete, never solid.
- **Shortcut:** pass `shortcut="a"` and the button shows a keycap after the label (on primary it takes `on-accent` at 80%). Every button whose action has a keyboard shortcut shows it.
- **Loading:** spinner replaces the icon, the button disables and sets `aria-busy`. Disabled is 45% opacity.

### Keycap (`Kbd`)
The signature element. 20px tall, 4px radius, `line-strong` border, Fira Code 11px in `muted`. Use it on buttons with shortcuts, in hints ("grab ⏎"), in the `?` dialog and in the rail footer. In the rail itself, section shortcuts (`g s`, `g q`, `g h`, `g ,`) are plain `subtle` mono text, not keycaps.

### Fields (`Field`, `Input`, `Select`)
- **Style:** 36px, `surface` background, 1px `control` border, 6px radius, 12px side padding, `subtle` placeholder. Hover darkens the border to `muted`.
- **Focus:** teal border plus a 2px teal ring at 25%.
- **Error:** `aria-invalid` turns the border rose and the ring rose; `Field` shows the error line in rose under the control and wires `aria-describedby`.
- **Label and hint:** label 13px/500 `fg` above, hint 12px `muted` below. Use `mono` on inputs that take hosts, ports, paths or keys.

### Switch (`Switch`)
36 by 20px track. Off: `raised` track with a `control` border and a `muted` knob. On: teal track and border with an `on-accent` knob. Label and optional description sit to the left.

### Query bar
The prompt. 48px, `surface`, `control` border (teal at 70% when focused), 8px radius, a teal `›` prompt glyph and teal caret, Fira Code 15px. A transparent input sits over a mirror that colours tokens as you type: operators `warn`, exclusions `danger`, phrases `info`. Ghost completion in `subtle`; an Enter keycap at the right. One per app, on Search.

### Tables and lists (`Table`, `THead`, `Th`, `Tr`, `Td`)
- **Frame:** 8px radius, `line` border, no fill on the body; header row 32px on `surface` with 12px/500 `muted` labels.
- **Rows:** 36px, 12px side padding, `line` divider, `raised` at 50% on hover, full `raised` when focused or selected (`aria-selected`). A row that changed flashes once (`flash`).
- **Cells:** `mono` for names and numbers, `muted` for secondary values, numbers right-aligned. `wrap` lets a release name wrap (see responsive rules).
- **Focused-row hint:** the focused search row shows "grab ⏎" (from `md`). Row action buttons show on hover and focus on pointer screens and stay visible below `md`.
- **Sortable headers:** pass `sort` and `onSort`; the header sets `aria-sort` and shows an arrow.

### Status (`StatusDot`, `Badge`, `ProgressBar`)
- **StatusDot:** 8px. `ok` filled green circle, `running` filled blue circle, `waiting` dashed amber ring, `failed` filled rose square, `idle` empty `line-strong` ring. Always next to a text label. Map job states with `dotFor()` and `stateLabels` in `web/src/lib/jobState.ts`; a downloading job held by a queue pause shows "Waiting".
- **Badge:** outlined tag, 20px, 4px radius, 11px/500. Neutral (`muted` on `line-strong`) for release attributes (1080p, WEB-DL, HDR, downloaded); status tones use the colour with a 40% border. Never filled.
- **ProgressBar:** 6px, round, `raised` track. Blue for running work, `muted` for queued or paused, other tones only for a finished state. Omit `value` for an indeterminate stage. Use `jobProgress()` for jobs. Always pass a `label`.

### Containers and banners
- **Panel:** `surface`, 1px `line` border, 8px radius, 16px padding. No shadow.
- **Banner:** a full-width line inside the page, 8px radius, 10% status tint with a 40% border, 16px by 10px padding, 14px status icon, 13px text, optional `sm` action button. Say what happened, what Downstream did and what the user can do; the second part in `muted`. Severe (disk full, no server, load error) uses `danger` and `role="alert"`; the rest use `warn` and `role="status"`.
- **Offline banner:** pinned at the top of main content, full bleed with a bottom border instead of a radius.
- **Selection bar:** when queue rows are checked, a `raised` bar with a teal 40% border holds the bulk actions.

### Overlays (`Dialog`, `Menu`, toasts)
- **Dialog:** native `<dialog>` (focus trap, Esc, top layer). Centred, up to 520px, 8px radius, `line-strong` border, soft shadow. Header with title (16px/500) and close button, scrolling body, optional footer with right-aligned actions.
- **Drawer (`variant="drawer"`):** same component, slides in from the right, full height, left border, up to 560px, full screen on phones. Use it for detail and edit views that keep the list behind them: job detail, server, indexer and category editors, search result sources.
- **Menu:** 8px radius, `line-strong` border, `surface`, soft shadow, 4px inner padding, items 13px with an optional mono hint at the right. Arrow keys move, Enter picks, Esc or Tab closes.
- **Toast (`useToast().show`):** `success`, `info`, `error`. Max four visible. Success and info leave after 5s; errors stay until dismissed. Optional single action as an underlined text button.

### Empty, loading, error and offline states
- **Empty (`EmptyState`):** dashed `line-strong` border, 8px radius, centred 20px `subtle` icon, 16px/500 title, 13px `muted` copy capped at 52ch, then actions. One primary action at most.
- **Loading (`Skeleton`):** shimmer blocks in the shape of the real content, first load only. Refetches keep showing the old data. Buttons that start work use their `loading` state.
- **Error:** a `danger` banner with the message and a "Try again" button in place of the content. Partial failures (one indexer down) stay inline next to the results; they never blank the screen.
- **Offline:** the offline banner, the status line shows "no connection" with a rose square, and write actions disable until the connection returns.
- **Screen-by-screen states:** see [docs/ux-flows.md](docs/ux-flows.md).

### Navigation
- **Rail (from `md`):** 196px, right `line` border. Brand `~/downstream` in Fira Code 15px with teal `~/`. Items 14px, 6px radius, `muted`; hover and active are `raised` with `fg`; active sets `aria-current="page"`. Each item shows its g-shortcut at the right in `subtle` mono; Queue shows its active-job count in `muted` mono, History the number of jobs that failed since History was last opened in `danger` mono (a status signal, so it may take the status colour). Footer: `?` shortcuts and the theme toggle.
- **Tab bar (below `md`):** four equal tabs on `surface` with a top `line` border, 16px icon over an 11px label, `muted`; the active tab is teal.

### Status line (`StatusLine`)
34px, `bg`, top `line` border, Fira Code 12px `muted`, one line that never wraps. Left to right: connection dot (green circle, dashed amber ring, rose square; `role="img"` with a label), speed in `fg` with the sparkline, the current stage in `info` or "paused" in `warn`, queue summary and ETA, speed limit, pause/resume with its `p` keycap, then at the right the first warning (amber, or rose for disk full) and free space. It is the one place that is always visible; keep it to one line.

### Speed chart (`SpeedPanel`, `SpeedSparkline`)
Rules for any chart in Downstream, from the queue's speed panel:
- **One series in `info`.** 2px line, area wash at 10% of the same colour. No legend for one series; the title names it ("Speed · last minute").
- **Grid:** solid 1px `line` hairlines at max and half, the baseline in `line-strong`. Three y ticks in `subtle` mono 11px, rounded to clean values (`speedScaleMax`). Time labels "60 s ago" and "now".
- **Limit line:** 1px `warn` with a small "limit" label.
- **Reading:** a crosshair in `muted` and a tooltip on `raised` (value in mono, "n s ago" under it) on hover; the same with arrow keys, Home and End when focused. The latest point is an 8px `info` dot ringed in `surface`.
- **Text:** a summary (now, average, peak) as the `aria-label`, a `dl` of now/avg/peak/limit above the chart, and an idle message when nothing downloaded.
- **Sparkline:** 48 by 14px, 1.5px `info` line over a `line` baseline, decorative (`aria-hidden`) because the number next to it says the value.
- Geometry helpers live in `web/src/lib/sparkPath.ts`; reuse them.

### Icons (`Icon`)
An authored set on a 16px grid, 1.5px stroke, round caps and joins, `currentColor`. Add a path to `Icon.tsx` when a screen needs a new icon. No icon package, no emoji, no text glyphs as icons.

## 6. Do's and Don'ts

### Do:
- **Do** use the `--c-*` tokens through their Tailwind names (`bg-surface`, `text-muted`, `border-control`) and nothing else for colour.
- **Do** keep teal to its six jobs: prompt, focus ring, selection, active nav, primary button, brand `~/`.
- **Do** use `info` for anything running, `ok` for done, `warn` for waiting or a warning, `danger` for failure, and always pair the colour with a word and, for dots, a shape.
- **Do** show the keycap on every action that has a shortcut, and keep `docs/ux-flows.md` and the `?` dialog in sync when you add one.
- **Do** set release and file names in Fira Code, break release names with `breakName()`, and middle-truncate file names.
- **Do** use `control` (3:1) for borders of anything typed into or toggled, and `line`/`line-strong` only for decoration.
- **Do** write banners and errors as: what happened, what Downstream already did, what you can do.
- **Do** use the 160ms ease-out transition and let the global reduced-motion rule handle accessibility.
- **Do** check new screens in light and dark, at phone, tablet and desktop widths, and add new components to `/design`.

### Don't:
- **Don't** build pastel status pills in rounded cards on a grey admin dashboard. Status is a dot and a word, or an outlined badge.
- **Don't** use neon, glow, gradients on surfaces or glassmorphism. The reference is a modern terminal, not a gaming rig.
- **Don't** put shadows on anything that does not float. Only dialogs, menus, toasts and tooltips get one.
- **Don't** use more than one solid teal primary button per view, and never use solid status fills for buttons.
- **Don't** colour body text, names or numbers with status colours.
- **Don't** use teal for decoration, links, headings, icons or data series.
- **Don't** add uppercase eyebrows, letter-spaced kickers or bold (600+) weights.
- **Don't** add raw hex values, Tailwind palette colours, new radii or one-off font sizes in screens.
- **Don't** place inputs or switches on a `raised` panel; the control border drops below 3:1 there.
- **Don't** add a legend to a single-series chart or encode a second series without a design change here first.
- **Don't** poll for live data or add per-component motion opt-outs.
