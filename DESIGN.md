---
name: Downstream
description: Self-hosted Usenet downloader whose web UI is a calm evening workspace in fjord blue, where depth replaces frames.
colors:
  deep: "#1c222b"
  page: "#252c37"
  rise: "#303a48"
  hair: "#3b4657"
  edge: "#798496"
  ink: "#eef1f5"
  ink-2: "#d3dae4"
  mute: "#a3aec0"
  frost: "#86c3d4"
  on-frost: "#1c222b"
  mid: "#7499bd"
  far: "#557aa3"
  done: "#9fc79a"
  wait: "#e6c384"
  fail: "#e88f8a"
  scrim: "#10141a8c"
  select: "#eef1f538"
  deep-papier: "#ebe6dc"
  page-papier: "#f8f6f1"
  rise-papier: "#e9e4d9"
  hair-papier: "#d3cbbc"
  edge-papier: "#777b80"
  ink-papier: "#1e2329"
  ink-2-papier: "#353c45"
  mute-papier: "#5f6772"
  frost-papier: "#2c6c8c"
  on-frost-papier: "#f8f6f1"
  mid-papier: "#5a8fab"
  far-papier: "#8fb4c7"
  done-papier: "#376f41"
  wait-papier: "#7f5c12"
  fail-papier: "#b23f3a"
  scrim-papier: "#3c342847"
  select-papier: "#1e232938"
typography:
  query:
    fontFamily: "Albert Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.625rem"
    fontWeight: 400
    lineHeight: "2rem"
    letterSpacing: "-0.01em"
    fontFeature: "tnum"
  title:
    fontFamily: "Albert Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "1.125rem"
    fontWeight: 500
    lineHeight: "1.5rem"
    letterSpacing: "-0.01em"
    fontFeature: "tnum"
  body:
    fontFamily: "Albert Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.9375rem"
    fontWeight: 400
    lineHeight: "1.3125rem"
    fontFeature: "tnum"
  small:
    fontFamily: "Albert Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.84375rem"
    fontWeight: 400
    lineHeight: "1.25rem"
    fontFeature: "tnum"
  label:
    fontFamily: "Albert Sans, ui-sans-serif, system-ui, sans-serif"
    fontSize: "0.78125rem"
    fontWeight: 500
    lineHeight: "1rem"
    fontFeature: "tnum"
rounded:
  part: "4px"
  control: "6px"
  surface: "8px"
spacing:
  page-x: "32px"
  page-x-phone: "16px"
  page-top: "24px"
  side-column: "288px"
  top-bar: "48px"
  row: "56px"
  run-bar-inset: "16px"
components:
  button-primary:
    backgroundColor: "{colors.frost}"
    textColor: "{colors.on-frost}"
    typography: "{typography.small}"
    rounded: "{rounded.control}"
    padding: "0 14px"
    height: "36px"
  button-primary-sm:
    backgroundColor: "{colors.frost}"
    textColor: "{colors.on-frost}"
    rounded: "{rounded.control}"
    padding: "0 12px"
    height: "30px"
  button-secondary:
    backgroundColor: "{colors.rise}"
    textColor: "{colors.ink}"
    typography: "{typography.small}"
    rounded: "{rounded.control}"
    padding: "0 14px"
    height: "36px"
  button-secondary-hover:
    backgroundColor: "{colors.hair}"
  button-outline:
    textColor: "{colors.ink}"
    rounded: "{rounded.control}"
    padding: "0 14px"
    height: "36px"
  button-outline-hover:
    backgroundColor: "{colors.rise}"
  button-ghost:
    textColor: "{colors.mute}"
    rounded: "{rounded.control}"
    height: "36px"
  button-ghost-hover:
    backgroundColor: "{colors.rise}"
    textColor: "{colors.ink}"
  button-danger:
    textColor: "{colors.fail}"
    rounded: "{rounded.control}"
    height: "36px"
  field:
    backgroundColor: "{colors.deep}"
    textColor: "{colors.ink}"
    typography: "{typography.body}"
    rounded: "{rounded.control}"
    padding: "0 12px"
    height: "40px"
  query-box:
    backgroundColor: "{colors.deep}"
    textColor: "{colors.ink}"
    typography: "{typography.query}"
    rounded: "{rounded.surface}"
    padding: "0 12px 0 20px"
    height: "64px"
  chip:
    textColor: "{colors.ink-2}"
    typography: "{typography.small}"
    rounded: "{rounded.control}"
    padding: "0 12px"
    height: "32px"
  chip-pressed:
    backgroundColor: "{colors.rise}"
    textColor: "{colors.ink}"
  badge:
    backgroundColor: "{colors.rise}"
    textColor: "{colors.ink-2}"
    typography: "{typography.label}"
    rounded: "{rounded.part}"
    padding: "0 6px"
    height: "20px"
  kbd:
    textColor: "{colors.mute}"
    typography: "{typography.label}"
    rounded: "{rounded.part}"
    height: "20px"
  table-row:
    textColor: "{colors.ink-2}"
    typography: "{typography.body}"
    height: "56px"
  table-row-selected:
    backgroundColor: "{colors.rise}"
  notice:
    backgroundColor: "{colors.rise}"
    textColor: "{colors.ink-2}"
    typography: "{typography.small}"
    rounded: "{rounded.control}"
    padding: "8px 16px"
  top-bar:
    backgroundColor: "{colors.deep}"
    textColor: "{colors.mute}"
    typography: "{typography.small}"
    height: "48px"
    padding: "0 32px"
  nav-segment-active:
    backgroundColor: "{colors.rise}"
    textColor: "{colors.ink}"
    rounded: "{rounded.control}"
    height: "28px"
    padding: "0 14px"
  nav-count-running:
    backgroundColor: "{colors.frost}"
    textColor: "{colors.on-frost}"
    typography: "{typography.label}"
    height: "18px"
  run-bar:
    backgroundColor: "{colors.rise}"
    textColor: "{colors.ink-2}"
    rounded: "{rounded.surface}"
    padding: "12px 16px"
    height: "68px"
  depth-band:
    backgroundColor: "{colors.hair}"
    rounded: "{rounded.part}"
    height: "8px"
  dialog:
    backgroundColor: "{colors.page}"
    textColor: "{colors.ink-2}"
    rounded: "{rounded.surface}"
    width: "520px"
---

# Design System: Downstream

## 1. Overview

**Creative North Star: "The Fjord Chart"**

Downstream is a calm evening workspace where depth replaces frames. Surfaces are tonal steps of fjord blue (deep under page under rise in the dark theme "Fjord"; warm paper in the light theme "Papier"), divided by single hairlines instead of boxes. Anything that is running shows as a stepped band of depth tints, and frost blue means "running now" and nothing else. The system rejects the category default of a grey admin dashboard with a navigation sidebar, one main card and pastel status pills, and it keeps nothing of the retired D1 terminal look: no Schibsted Grotesk, no Fira Code, no left rail, no keycap styling as decoration.

The density is airier than D1: 56 px table rows, a 26 px query, 15 px body text. The layout is "Laufleiste": full pages under one 48 px top bar edge to edge, a 288 px side column where a page needs filters or sections, and a run bar floating 16 px over the bottom of every page that pulls up into the queue as a sheet. The feel is calm, harmonious and modern, not playful or colourful, not cold or technical, and never a copy of macOS or Windows. Dark Fjord is the default and was designed first; Papier is a complete alternative. `lib/theme.ts` follows the system preference with a remembered three-way override (System, Light, Dark) via `<html data-theme>`.

Motion is short and explains what changed. There is one authored move, a grabbed release travelling into the run bar and the queue pulling up out of it; every other change is a 160 ms ease-out transition that can be interrupted midway and reverse from where it is.

The source of truth is the code: tokens in `web/src/index.css`, primitives in `web/src/components/ui/`, the shell in `web/src/components/shell/`, and the living token page `web/src/pages/DesignPage.tsx`, which also computes every contrast pair below in both themes.

**Key Characteristics:**
- Tonal steps and hairlines, no cards, gradients, glass or glow; one shadow, under the run bar.
- Frost is rare: running work and the one primary button per view.
- Every state carries a shape and a word, never colour alone.
- Albert Sans only, five sizes, tabular numerals, no monospace anywhere.
- Radii 8 / 6 / 4: surfaces, controls, small parts.
- The page scrolls as a window; side columns stick under the top bar; the run bar floats over everything.
- Phone below 760 px: the sections move to a bottom tab bar and the run bar sits above it.

**The Layout Contract Rule.** `<main id="main">` is a flex column without padding (`flex min-h-[calc(100dvh-var(--shell-top))] flex-col`). Each page sets its own padding: 32 px horizontally and 24 px on top (`px-8 pt-6`), 16 px on the phone (`max-[759px]:px-4 max-[759px]:pt-4`), and ends every scrolling column with `pb-(--shell-bottom)` so the run bar never covers the last line. The shell lays a floor of `bg-page` from the window bottom up to `--runbar-clear` (z 31, over the page and the top bar, under the queue sheet), so the page visibly ends 12 px above the run bar and nothing scrolls under it. Anything sticky at the bottom sits at `bottom-[var(--runbar-clear)]` (today the toast region). A side column is a page grid `grid-cols-[288px_minmax(0,1fr)]` with one `border-r border-hair`, sticky at `top-(--shell-top)`; when it is taller than the window (search filters, history filters, the queue's job detail) it may scroll on its own inside `max-h-[calc(100dvh-var(--shell-top))]`, but the window is the main scroller and there is no inner page scroll container. Offline, `<main>` is `inert` and its content keeps full contrast; it is not dimmed.

**The Shell Metrics Rule.** `useShellMetrics` measures the shell and publishes `--shell-top` (top bar plus offline banner), `--runbar-h`, `--runbar-clear` (window bottom to 12 px above the run bar) and `--shell-bottom` (window bottom to 32 px above the run bar) on `<html>`. Pages consume these variables; they never hard-code the bar heights.

**The 760 Rule.** The phone breakpoint is 760 px, written `max-[759px]:` and `min-[760px]:`. Tailwind's `sm:` / `md:` / `lg:` are not the system's breakpoints. The steps as built:
- below 760: phone. The top bar keeps the wordmark, the connection state when it is not open, and an icon-only Add NZB; sections move to the 60 px `TabBar`; the theme choice lives in Settings; the run bar shows pause, the job with a one-line state, and an icon opener; side columns stack or become bottom sheets.
- below 1100 (`max-[1099px]:` / `min-[1100px]:`): the run bar drops the queue summary and the "limit X" link; History moves the category under the name; the Queue page switches from list beside detail to list or detail; the top bar grid becomes `auto 1fr auto`; secondary table columns in Settings hide.
- 760 to 999: the connection word becomes screen-reader only (`min-[760px]:max-[999px]:sr-only`); the shape stays, and the phone bar shows the word again.
- below 1000: the theme choice leaves the top bar (`max-[999px]:hidden`); it stays in Settings › Appearance.
- below 920: the section icons in the top bar's segmented navigation hide.

**The Editor Grid Rule.** Settings editors and the first-run server and indexer forms use `FieldGrid` (`pages/settings/editorGrid.tsx`): a container query at 40 rem, six columns when the form is wider (`@min-[40rem]:grid-cols-6`), two when narrower, gaps 20 px by 16 px. Fields take spans from `editorSpans.ts` (`half`, `third`, `wideHalf`, `twoThirds`, `full`). Layout follows the form's width, not the window's.

**The Long Name Rule.** Release names and paths have no spaces. Render them through `breakName` (`lib/breakName.tsx`), which inserts `<wbr>` after `.`, `_`, `-` and `/`, so they wrap at those points instead of mid-word. History's final path takes a full row (`col-span-full`).

## 2. Colors

A blue-grey ground close to Nord in Fjord and a warm paper white with deep fjord blue in Papier, both carried by tonal steps; colour beyond the neutrals is reserved for running work and for state. Each token has the same name in both themes. The frontmatter lists Fjord under the plain name and Papier with the `-papier` suffix; in code there is only the plain name, redefined under `prefers-color-scheme: light` and `:root[data-theme='light']`, and exposed to Tailwind via `@theme inline` (`bg-page`, `text-ink`, `border-hair`, ...).

### Primary
- **Frost** (`frost`): running now. The last step of a running depth band, the running state ring, the running count on Queue, and the fill of the one primary button per view. Offline the shell sets `--frost: var(--mid)` on `<main>`, so nothing on a stale page claims to be running.
- **On Frost** (`on-frost`): text and icons on a frost fill (8.2:1 in Fjord, 5.36:1 in Papier).

### Secondary
- **Far** (`far`) and **Mid** (`mid`): the first and middle steps of a depth band. Running work steps far, mid, frost; waiting work stops at mid; finished, waiting and failed bands end in their state colour.

### Tertiary
- **Done** (`done`): finished, filled dot, "Downloaded".
- **Wait** (`wait`): waiting, paused, warnings.
- **Fail** (`fail`): failed, errors, the danger button's word, an invalid field's border.

### Neutral
- **Deep** (`deep`): the top bar, the tab bar, sunken fields and the query box, the syntax list.
- **Page** (`page`): the page ground and dialogs.
- **Rise** (`rise`): raised surfaces (notice, menu, toast, run bar, queue sheet via `surface-rise`), hovered and selected rows, the active nav segment, pressed chips, badges, skeletons, secondary buttons on the page.
- **Hair** (`hair`): hairlines between areas and under the top bar, the band track, menu item hover, the plain nav count.
- **Edge** (`edge`): borders of fields and the off switch, the 1 px selection outline, the badge edge on hovered rows. It exists because hair is under 3:1 against page (1.47:1 Fjord, 1.49:1 Papier); edge reaches 3.72:1 / 3.04:1 on page / rise in Fjord and 3.94:1 / 3.36:1 in Papier.
- **Ink** (`ink`): names, headings, values, the focus ring, the caret.
- **Ink 2** (`ink-2`): body text (the base `html` colour), the on state of a switch, checkbox and radio accent.
- **Mute** (`mute`): secondary text, labels, column heads, placeholders, icons at rest.
- **Scrim** (`scrim`): the backdrop under dialogs and the queue sheet.
- **Select** (`--select`, ink at 22 %): text selection and the one-time `flash` of a changed row. Not a Tailwind colour.

### Per-surface button variables
`--btn` (fill of secondary buttons, hover of outline and ghost), `--btn-hover` and `--btn-edge` (outline and danger borders) default to rise / hair / hair on `:root`. A raised surface steps them one tone up so controls stay visible on it: `surface-rise` sets `--btn: var(--hair)` and mixes `--btn-hover` and `--btn-edge` toward ink and mute; hovered and selected table rows do the same and also set `--tag-edge: var(--edge)` so a badge keeps an outline on the raised fill. The query box sets its own `--btn`. Components read `bg-(--btn)`, never a fixed colour, for these roles.

### Named Rules
**The Frost Rule.** Frost means running now, plus the one primary button per view, plus the lower chevron of the `Logo`, which is brand, not state (it stays frost offline, since the top bar is outside `<main>`). Links, active chips, toggles, focus, the query box and the onboarding step markers are never frost. The Switch's on state is ink-2, not frost. A queue count turns plain (hair fill) when the queue is paused or the daemon is offline.

**The Grab Rule.** In search results the frost Grab is the primary button, so it may not repeat down a column at rest. With a fine pointer (`pointer-fine:`) Grab and its category menu appear on row hover or focus-within only, and a "Downloaded" state shows in their place at rest when the release was fetched before. Without a fine pointer (`not-pointer-fine:`, touch or no pointer) every row shows Grab, outlined (`--btn-edge` border, transparent fill, ink text) on every row that is not focused; frost stays on the focused or busy row only. On the phone Grab is always the outlined 44 px form. The Queue's per-row pause button follows the same reveal pattern.

**The Contrast Floor Rule.** Text reaches 4.5:1 and band ends and control edges 3:1 against deep, page and rise in both themes (DesignPage, "Contrast"). Papier `done`, `wait`, `mid`, `far`, `on-frost` and `edge` differ from the prototype to get there. Papier `mid` stays at 2.19:1 against the hair track because darker it would merge with frost, so every depth band shows its percentage as text beside it (`Band`). Never show a band without its number.

## 3. Typography

**Display Font:** none; there is no display face.
**Body Font:** Albert Sans (with `ui-sans-serif, system-ui, sans-serif`), self-hosted as a variable woff2 (`web/src/assets/fonts/albert-sans-latin-wght.woff2`, weight 100 to 900, SIL OFL 1.1 licence beside it), `font-display: swap`.
**Label/Mono Font:** none. There is no monospace in the UI.

**Character:** One quiet humanist sans for everything, set with tabular numerals on `html` so sizes, speeds and percentages line up in columns and do not jitter while they count. Hierarchy comes from five sizes, weight 500 for names and headings, and the ink / ink-2 / mute steps, never from a second face.

### Hierarchy
The Tailwind theme resets `--text-*` and defines exactly these five; no other size utility exists.
- **Query** (`text-query`, 400, 26 px / 32 px, -0.01em in the field): the search query field only, the largest text on any page.
- **Title** (`text-title`, 500, 18 px / 24 px, -0.01em): page and section headings, dialog titles, the wordmark (600), the run bar's speed figure, empty-state titles.
- **Body** (`text-body`, 400, 15 px / 21 px): the base size on `body`; release and job names (500 in ink), table cells, field values, descriptions.
- **Small** (`text-small`, 400, 13.5 px / 20 px): secondary lines, state words, buttons (500), chips, notices, toasts, hints and errors, the top bar.
- **Label** (`text-label`, 500, 12.5 px / 16 px): field labels and column heads in mute, badges, keycaps, nav counts (600), tab bar words, band percentages.

`h1`, `h2`, `h3` take ink, weight 500 and -0.01em by the base layer.

### Named Rules
**The One Face Rule.** Albert Sans is the only face. The base layer sets `code, kbd, samp, pre { font-family: inherit }`, because Tailwind's preflight would otherwise give them the system mono; file names, keys, query operators and tool output stay in Albert Sans. `font-mono` is never used.

**The Five Sizes Rule.** Use only `text-label`, `text-small`, `text-body`, `text-title`, `text-query`. A new size means a change to `index.css` and this file first.

## 4. Elevation

The system is flat and layered by tone. Depth comes from the steps deep, page, rise (lighter means closer in Fjord; in Papier page is lightest and deep and rise are the tinted steps), and one hairline (`border-hair`) separates neighbouring areas. Raised surfaces (notice, menu, toast, run bar, queue sheet) are `surface-rise` with a hairline border. Dialogs are the page tone with a hairline over the scrim, with no shadow: the scrim already separates them.

### Shadow Vocabulary
- **Run** (`shadow-run`, `--shadow-run-value`: `0 14px 36px -10px rgb(0 0 0 / 0.55)` in Fjord, `0 14px 36px -10px rgb(60 48 30 / 0.28)` in Papier): under the run bar only, the one layer that floats over scrolling content. It is removed while the queue sheet is open (`transition-shadow`, `--motion-slow`). Tailwind's other shadows are reset (`--shadow-*: initial`).

Selection is not elevation: a selected table row (`Tr selected`) and the open queue job are `bg-rise` plus a 1 px `edge` outline all round (`outline-1 -outline-offset-1 outline-edge`), so the selection reads without its fill.

### Motion
Motion lives in the theme beside elevation:
- **Default** (`--default-transition-duration: 160ms`, `--default-transition-timing-function` and `--ease-out`: `cubic-bezier(0.16, 1, 0.3, 1)`): every hover, colour and state transition. Transitions, not keyframes, so a change can be interrupted and reverse midway.
- **Slow** (`--motion-slow: 280ms`): closing the queue sheet, the scrim, dialog and toast entry, band width changes, the open-queue chevron, `enter-reveal`.
- **Travel** (`--motion-travel: 460ms`): the queue sheet pulling up out of the run bar (a `clip-path` transition from the run bar's footprint, with its content fading in after 120 ms). The grab flight uses the same 460 ms.
- **`enter-rise`**: something that appears in place (a `Notice`, the queue's job detail) fades in and settles 4 px. It is a transition from `@starting-style`, so a quick change retargets it.
- **`enter-reveal`**: an inline detail or editor opening under its row (History detail, Settings editors) is uncovered from the top by the `reveal` keyframes (fade plus `clip-path: inset(-8px -8px 100% -8px)` to `inset(-8px)`) in `--motion-slow`. The clip reaches 8 px past the box so focus rings at the edge are not cut, and because it is an animation it leaves no clip-path behind, so a menu inside can reach past the box. Nothing animates height.
- **`animate-flash`** (900 ms, ease-out): a changed row flashes once in `--select`, then settles.
- **`animate-breathe`** (1.6 s, ease-in-out, infinite): skeletons and the indeterminate band breathe to 55 % opacity. No shimmer, no gradient sweep.
- **Grab flight** (`shell/useFlight.ts`, Web Animations API): the grabbed name curves from its row into the run bar's `data-flight-target` (the queue summary, or the current job below 1100 px), shrinks to fit, fades in 120 ms, and the target settles over 480 ms. Escape or hiding the tab lands every flight at once.

**The Reduced Motion Rule.** The base layer cuts every CSS animation and transition to 0.01 ms under `prefers-reduced-motion: reduce`, which covers everything above that is CSS. Script-driven motion is not covered by that rule: anything animated from JavaScript (WAAPI, as in `useFlight`) must check `matchMedia('(prefers-reduced-motion: reduce)')` itself and skip the move.

**The Flat By Default Rule.** If a surface needs a shadow to read as separate, it is on the wrong tone. Step it to rise and give it a hairline instead.

## 5. Components

Every primitive is in `web/src/components/ui/`; the shell is in `web/src/components/shell/`. `cn()` (`lib/cn.ts`) joins classes and resolves Tailwind conflicts for the groups the UI uses, so a caller's later class wins (a caller's `h-8` replaces a component's `h-10`). Touch targets grow to 44 px with `pointer-coarse:`. Icons are the authored 16 px, 1.5 px stroke set in `Icon.tsx`; there is no icon package.

### Buttons
Quiet, tonal and small; the frost one is rare.
- **Shape:** gently curved controls (`rounded-control`, 6 px) with a 1 px border slot; `md` is 36 px high with 14 px sides, `sm` 30 px with 12 px sides; both 44 px on coarse pointers. Label in `text-small` 500.
- **Primary:** frost fill, on-frost text, weight 600, hover mixes 14 % ink into frost. One per view (Grab, Save, Add).
- **Secondary** (default): `bg-(--btn)`, ink text, hover `bg-(--btn-hover)`.
- **Outline:** `--btn-edge` border, transparent, hover `bg-(--btn)`. The second action beside a secondary one, "Open queue", Add NZB in the top bar.
- **Ghost:** no fill, mute text; hover fills `--btn` and turns ink. Icon buttons and quiet actions.
- **Danger:** `--btn-edge` border with the fail word; hover strengthens the border to fail instead of filling, so the word keeps its contrast on raised surfaces.
- **States:** disabled at 50 % opacity, `loading` shows a spinner and `aria-busy` (70 %). `shortcut` adds a `Kbd` after the label. `buttonClasses()` gives a `Link` the same look.

### Chips
- **Style:** 32 px, `rounded-control`, hairline border, ink-2 text, hover rise. Filters, recent searches, removable query operators (`trailingIcon="close"`).
- **State:** a pressed chip (`aria-pressed`) drops its border, fills rise, turns ink 500 and leads with a check mark, so it does not rely on the fill.

### Badge
A quiet tag, never a coloured pill: rise fill, `rounded-part`, 20 px, `text-label` 500. Tones `neutral` and `info` are ink-2 (info is not frost); `ok`, `warn`, `danger` colour the word done, wait, fail. On a hovered or selected row it picks up `--tag-edge` as an inset 1 px outline.

### State
The shape and the word together (`State`), or the shape alone (`StatusDot`, 9 px) where the word sits elsewhere. ok: filled done dot. running: 2 px frost ring. waiting: dashed wait ring. failed: fail square. idle: mute ring. paused: two wait bars. `wrap` lets a long state line wrap. Every state in the UI uses this, including the connection in the top bar, the run bar's state, run bar warnings and field errors.

### Depth band
`ProgressBar`: an 8 px hair track (`rounded-part`) with the done part drawn as equal stepped segments. Tone `info` (running) steps far, mid, frost; `muted` (waiting) far, mid; `ok` / `warn` / `danger` end in done / wait / fail. No value means an indeterminate breathing band. Width changes take `--motion-slow`. `Band` (shell) pairs it with the percentage in `text-label` mute; use `Band` wherever a band stands for a job.

### Cards / Containers
There are no cards. Pages run to the edges; areas are divided by one hairline.
- **Notice:** an inline raised line inside a page (`surface-rise`, `rounded-control`, min 48 px, 8 px by 16 px padding, `text-small`): the `State` word first in ink 500, then what it means, actions at the end. It enters with `enter-rise`. Not a toast, not a banner.
- **EmptyState:** left-aligned, no frame, max 640 px: an optional mute icon, a title, a mute explanation up to 60ch, actions.
- **Skeleton:** a flat rise shape in the size of the real content, `animate-breathe`; first loads only.
- **Dialog:** native `<dialog>`, page tone, hairline, scrim backdrop, no shadow; title in `text-title`, close as a ghost icon, footer actions right-aligned over a rise hairline. Variants `dialog` (centred, 520 px, `rounded-surface`), `drawer` (from the right, full screen on phones), `sheet` (from the bottom, inset on wider screens). It fades and lifts in over `--motion-slow` via `starting:`.
- **Menu:** `surface-rise`, `rounded-surface`, hairline, 4 px padding, min 192 px; items 32 px in `text-small`, hover and focus fill hair; an item may carry a mute hint. Arrow keys move, Enter picks, Escape or Tab closes and returns focus.
- **Toast** (`ToastProvider`, `useToast`): `surface-rise`, `rounded-surface`, hairline, max 380 px, fixed bottom-right at `bottom-[var(--runbar-clear)]` so it sits just above the run bar. An icon in done, fail or mute, title in ink, detail in mute, an optional underlined action. Success and info leave after 5 s; errors stay. At most four.

### Inputs / Fields
- **Style:** sunken: `bg-deep`, 1 px `border-edge`, `rounded-control`, 40 px, 12 px sides, `text-body` ink, mute placeholder. `Select` adds a mute chevron. `Field` stacks the label (`text-label` 500 mute), the control, then the error and the hint, both wired with `aria-describedby`; the hint stays when an error shows.
- **Focus:** the base 2 px ink ring, offset 1 px on fields.
- **Error / Disabled:** `aria-invalid` turns the border fail; the error line carries the failed square beside its words in fail. Disabled at 50 %.
- **Query box** (`pages/search/QueryBar.tsx`): 64 px (56 on the phone), `rounded-surface`, deep with a hairline; the query in `text-query`. The focus ring is drawn on the box, not the input: `has-[input:focus-visible]:outline-2 outline-offset-2 outline-ink`.
- **Choice:** `Checkbox` and `Radio` are native inputs (15 px, ink-2 accent) in a row that is the hit area (26 px, 44 px on touch), with an optional mute count at the end.
- **Switch:** 36 by 20 px track. Off: `bg-deep` with an edge border and a mute knob. On: ink-2 track and border with a page knob. Never frost.
- **Kbd:** a keycap for shortcuts only: 20 px, `rounded-part`, hairline border, `text-label` mute, Albert Sans.
- **SecretInput** (`components/SecretInput.tsx`): a password field with a ghost eye button (eye, eyeOff while shown; label "Show what you typed" or "Show <what>") that shows what was typed. On its own it keeps the visibility and shows the button once there is text. With `visible` and `onToggle` the parent owns the visibility (the login forms hide it again after a request) and the button is always there.

### Tables and rows
`Table`, `THead`, `Th`, `Tr`, `Td`: no frame. Column heads are 28 px `text-label` 500 mute, optionally sortable with an arrow icon. Rows are 56 px, divided by a rise hairline, hover rise. `selected` gives rise plus the 1 px edge outline all round; `flash` runs `animate-flash` once. Hovered and selected rows step `--btn`, `--btn-hover`, `--btn-edge` and set `--tag-edge`. List-shaped rows outside tables (queue jobs, History, server rows) follow the same rules: rise hover, hairline dividers, the open item raised with the edge outline.

### Charts
Hand-made SVG in `components/charts/` (`BarChart`, `HBarList`); there is no chart library. Settings › Statistics is the only user.
- **Series colours** come from the existing tokens, never new hexes, and never frost (frost means running now). Stacked series use `mid`, `far` and `ink-2` for the three largest, and every further series is folded into one "Other" in `edge`. A single series is `mid`. Failures and errors use `fail` and always carry a word. Adjacent stacked segments are separated by a 1 px `page` gap, so two close tones still read as two.
- **Never colour alone.** Every chart has a legend with a swatch and a word per series, a `role="group"` name that says what it shows (the chart is one focus stop with arrow keys, so not `img`), and its numbers as text: `BarChart` ships a visually hidden table, `HBarList` prints the value beside each bar.
- **Axes and grid.** Hairline grid (`hair`, 1 px) at most four lines, no vertical grid, no axis line. Tick labels are `text-label` `mute`; the y labels sit on the grid lines and use the shared byte formatter, the x labels are thinned so they never overlap. Bars are square and at least 2 px high when the value is above zero, so a small day does not vanish.
- **Tooltips.** Hovering a bar, or the arrow keys on the focused chart, show its bucket and values in a `surface-rise` note with a hairline, `text-label`, no shadow. The chart takes focus as one stop and the left and right arrow keys move the tooltip from bar to bar; the hidden table is the screen-reader reading.
- **Empty.** A chart with no data draws no axes. The page shows an `EmptyState` that says what is recorded and from when; a range with no activity but older data keeps the chart frame with a muted "No downloads in this range" line.
- **Both themes.** Fills use `fill-*` classes of the tokens, so Fjord and Papier switch with the theme. The series tones keep 3:1 against `page` in both themes except `far`, which is why every value is also text.

### Navigation
- **Logo** (`Logo`): the mark, two chevrons pointing down, `mid` above `frost` like the last steps of a depth band, 3 px round strokes on a 24 px grid. It always sits before the wordmark (top bar, login and first run) and is never used alone in the UI. The favicon (`web/public/favicon.svg`) is the same mark in Fjord colours on a `deep` tile with 7/32 corner radius, so it reads on light and dark browser tabs; its stroke is a little heavier (3.5 on the 14-unit chevron, against 3 in the UI) so it holds at 16 px.
- **Top bar** (`TopBar`): 48 px, edge to edge, `bg-deep` with a bottom hairline, 32 px sides (16 on the phone), `text-small` mute. On the left the `Logo` (20 px, 8 px gap) and the wordmark "Downstream" in `text-title` 600 ink; in the centre a segmented control (`SectionLinks kind="bar"`: page-tone track, 3 px padding, `rounded-surface`) whose links are 28 px, the active one rise and ink 500 with `aria-current`; then, only while the event stream is not open, the connection `State` (Connecting idle, Reconnecting waiting, Offline failed; nothing when connected), `ThemeToggle` and an outline Add NZB. It shows no free space: low disk space arrives as a run bar warning. It is sticky at the top together with the `OfflineBanner`.
- **Counts** (`NavCount`): an 18 px rounded count beside Queue (running jobs, frost) and History (new failures, hair fill, ink text), with a screen-reader word after it.
- **Tab bar** (`TabBar`, phone only): fixed at the bottom, 60 px plus the safe area, deep with a top hairline, four columns of a 22 px icon over a `text-label` word, the count on the icon's corner.
- **Offline banner** (`OfflineBanner`): full width under the top bar, rise with a hairline, the failed state "Can't reach Downstream" and when the page was last seen. The page below stays at full contrast and read-only.
- **Skip link:** "Skip to content", page-tone text on an ink fill, visible on focus.

### Run bar (signature)
`RunBar`: fixed 16 px from the left, right and bottom edges (8 px sides and above the tab bar on the phone), min 68 px, `surface-rise`, `rounded-surface`, hairline, `shadow-run`. A six-column grid `40px 216px 1fr auto auto auto`: a round 40 px pause/resume button, the state word over its line, the current job's name (`breakName`) over its `Band`, the speed in `text-title` with "limit X" linking to Settings › Downloads, the queue summary ("1/3 active": active jobs out of active plus waiting, `activeSummary`; bytes left), and "Open queue". Below 1100 px the summary and the limit go (`40px 176px 1fr auto auto`); on the phone it is `44px 1fr 44px`. Up to two warnings (most severe first, `sortWarnings`, `warningsInRunBar`) sit under a hairline inside it, each a `State` with its message and a link; the rest are on the Queue page. Offline it is inert and says when it last saw the queue.

### Queue sheet (signature)
`QueueSheet` with `SheetHost` and `sheetContext`: the queue (and the Add NZB form) as a `surface-rise` sheet that pulls up out of the run bar. Closed, it is clipped to the run bar's footprint; open, it reaches 16 px under the top bar, over a scrim from the top bar down. It opens in `--motion-travel` and closes in `--motion-slow`; the run bar stays on top of its lower edge and loses its shadow. Focus moves in on open and returns to the opener on close; a link inside it closes it.

## 6. Do's and Don'ts

### Do:
- **Do** use the theme tokens through Tailwind (`bg-page`, `text-ink-2`, `border-hair`, `rounded-control`, `text-small`) and the `--btn*` variables; never a literal hex in a component.
- **Do** keep frost for running work and the one primary button per view; give everything else ink, ink-2 or mute.
- **Do** pair every state with its shape and word through `State` or `StatusDot`.
- **Do** mark selection as `bg-rise` plus `outline-1 -outline-offset-1 outline-edge`.
- **Do** border fields and switches with `edge`, because `hair` is under 3:1 against the page.
- **Do** show a band's percentage as text beside it (`Band`).
- **Do** keep the 2 px ink focus ring, offset 2 px, on everything focusable; draw it on the box for composite fields with `has-[input:focus-visible]`.
- **Do** follow the layout contract: padding per page (32 / 16 px), `pb-(--shell-bottom)` at the end of every scrolling column, side columns at 288 px with one `border-r border-hair`, sticky at `top-(--shell-top)`.
- **Do** write breakpoints as `max-[759px]:` / `min-[760px]:` and `max-[1099px]:` / `min-[1100px]:`.
- **Do** render release names and paths through `breakName`.
- **Do** give any JavaScript-driven animation its own `prefers-reduced-motion` check.
- **Do** change this file and `index.css` first when the system needs a new token, size or component.

### Don't:
- **Don't** bring back anything of the D1 terminal look: not its colours, fonts (Schibsted Grotesk, Fira Code), keycap styling or the left rail with one main area.
- **Don't** build a grey admin dashboard with a navigation sidebar, one main card and pastel status pills.
- **Don't** use cards, gradients, glass, backdrop blur or glow; don't add a second shadow.
- **Don't** make it look like a copy of macOS or Windows, and don't make it playful or colourful, or cold and technical.
- **Don't** use frost for links, chips, toggles, focus, step markers or anything that is not running now.
- **Don't** show a frost Grab on every row at rest.
- **Don't** mark selection or state with a coloured side stripe or a leading bar.
- **Don't** rely on colour alone for a state, a pressed chip or a selected row.
- **Don't** use monospace anywhere, or a type size outside the five.
- **Don't** use `sm:`, `md:` or `lg:` as layout breakpoints.
- **Don't** add an inner scroll container for a page, or padding on `<main>`.
- **Don't** animate height; reveal with `enter-reveal` and enter with `enter-rise`.
- **Don't** shimmer placeholders; they breathe.
- **Don't** dim the page when offline; make it inert and say so in the banner.
- **Don't** pull in an icon package or a glyph as an icon; add a path to `Icon.tsx`.
