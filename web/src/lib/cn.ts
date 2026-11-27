// Joins class names, skipping falsy values. When two classes set the same
// property under the same variants, the later one wins and the earlier one
// is dropped, so a caller's `h-8` replaces a component's `h-10` instead of
// depending on stylesheet order. Only the class groups the UI uses are
// known (sizes, spacing, text, colours, borders, radii, layout); any other
// class is always kept.

type Part = string | false | null | undefined

// Theme colour names (index.css, @theme). Text sizes are separate.
const colours = new Set([
  'transparent',
  'current',
  'deep',
  'page',
  'rise',
  'hair',
  'ink',
  'ink-2',
  'mute',
  'frost',
  'on-frost',
  'mid',
  'far',
  'done',
  'wait',
  'fail',
  'edge',
  'scrim',
])
const textSizes = new Set(['label', 'small', 'body', 'title', 'query'])
const fontWeights = new Set([
  'thin',
  'extralight',
  'light',
  'normal',
  'medium',
  'semibold',
  'bold',
  'extrabold',
  'black',
])
const displays = new Set([
  'block',
  'inline-block',
  'inline',
  'flex',
  'inline-flex',
  'grid',
  'inline-grid',
  'contents',
  'hidden',
  'table',
  'table-row',
  'table-cell',
])
const positions = new Set(['static', 'fixed', 'absolute', 'relative', 'sticky'])

// A later class of the key removes earlier classes of these keys too
// (`p-4` replaces an earlier `px-2`; `size-8` replaces `h-10` and `w-10`).
const covers: Record<string, string[]> = {
  p: ['px', 'py', 'pt', 'pr', 'pb', 'pl', 'ps', 'pe'],
  px: ['pr', 'pl', 'ps', 'pe'],
  py: ['pt', 'pb'],
  m: ['mx', 'my', 'mt', 'mr', 'mb', 'ml', 'ms', 'me'],
  mx: ['mr', 'ml', 'ms', 'me'],
  my: ['mt', 'mb'],
  size: ['w', 'h'],
  gap: ['gap-x', 'gap-y'],
  inset: ['inset-x', 'inset-y', 'top', 'right', 'bottom', 'left'],
  rounded: ['rounded-t', 'rounded-r', 'rounded-b', 'rounded-l'],
  overflow: ['overflow-x', 'overflow-y'],
  'border-w': ['border-w-x', 'border-w-y', 'border-w-t', 'border-w-r', 'border-w-b', 'border-w-l'],
}

const simplePrefixes = [
  'min-h',
  'max-h',
  'min-w',
  'max-w',
  'size',
  'h',
  'w',
  'px',
  'py',
  'pt',
  'pr',
  'pb',
  'pl',
  'ps',
  'pe',
  'p',
  'mx',
  'my',
  'mt',
  'mr',
  'mb',
  'ml',
  'ms',
  'me',
  'm',
  'gap-x',
  'gap-y',
  'gap',
  'inset-x',
  'inset-y',
  'inset',
  'top',
  'right',
  'bottom',
  'left',
  'z',
  'opacity',
  'leading',
  'tracking',
  'items',
  'justify-self',
  'justify-items',
  'justify',
  'self',
  'overflow-x',
  'overflow-y',
  'overflow',
  'shrink',
  'grow',
  'basis',
  'grid-cols',
  'col-span',
  'duration',
]

/** `[`/`(` value of an arbitrary class, or null. */
function arbitrary(value: string): string | null {
  return value.startsWith('[') || value.startsWith('(') ? value.slice(1, -1) : null
}

function isColour(value: string): boolean {
  const base = value.split('/')[0] ?? value
  if (colours.has(base)) {
    return true
  }
  const arb = arbitrary(base)
  // `bg-(--btn)`, `text-[color:...]`, `border-[#fff]`; a length is not a colour.
  return arb !== null && (arb.startsWith('--') || arb.startsWith('color:') || arb.startsWith('#'))
}

/** The property group of a utility without variants, or null when unknown. */
function groupOf(utility: string): string | null {
  const u = utility.startsWith('-') ? utility.slice(1) : utility
  if (displays.has(u)) {
    return 'display'
  }
  if (positions.has(u)) {
    return 'position'
  }
  if (u.startsWith('text-')) {
    const v = u.slice(5)
    if (textSizes.has(v) || /^\[\d/.test(v)) {
      return 'text-size'
    }
    if (['left', 'center', 'right', 'justify', 'start', 'end'].includes(v)) {
      return 'text-align'
    }
    return isColour(v) ? 'text-colour' : null
  }
  if (u.startsWith('bg-')) {
    return isColour(u.slice(3)) ? 'bg' : null
  }
  if (u.startsWith('font-')) {
    return fontWeights.has(u.slice(5)) ? 'font-weight' : null
  }
  if (u === 'border' || /^border-(\d+|\[\d[^\]]*\])$/.test(u)) {
    return 'border-w'
  }
  const side = /^border-([xytrbl])(?:-(\d+|\[\d[^\]]*\]))?$/.exec(u)
  if (side) {
    return `border-w-${side[1] ?? ''}`
  }
  if (u.startsWith('border-')) {
    return isColour(u.slice(7)) ? 'border-colour' : null
  }
  if (u === 'rounded' || u.startsWith('rounded-')) {
    // Corners and logical sides (tl, ss, e) are groups of their own; t/r/b/l are covered by `rounded`.
    const sideRound = /^rounded-(tl|tr|bl|br|ss|se|es|ee|s|e|t|r|b|l)(?:-|$)/.exec(u)
    return sideRound ? `rounded-${sideRound[1] ?? ''}` : 'rounded'
  }
  for (const prefix of simplePrefixes) {
    if (u === prefix || u.startsWith(`${prefix}-`)) {
      return prefix
    }
  }
  return null
}

/** Splits `md:hover:h-8` into its variants (`md:hover:`) and `h-8`, ignoring `:` inside brackets. */
function split(cls: string): [string, string] {
  let depth = 0
  let cut = 0
  for (let i = 0; i < cls.length; i++) {
    const c = cls[i]
    if (c === '[' || c === '(') {
      depth++
    } else if (c === ']' || c === ')') {
      depth--
    } else if (c === ':' && depth === 0) {
      cut = i + 1
    }
  }
  const utility = cls.slice(cut)
  // `!` (important) may sit at either end; it is part of the variant key.
  const important = utility.startsWith('!') || utility.endsWith('!')
  const bare = utility.replace(/^!|!$/g, '')
  return [cls.slice(0, cut) + (important ? '!' : ''), bare]
}

export function cn(...parts: Part[]): string {
  const classes = parts
    .filter((p): p is string => Boolean(p))
    .join(' ')
    .split(/\s+/)
    .filter(Boolean)
  // Walk from the end: the first class seen for a key wins.
  const taken = new Set<string>()
  const kept: string[] = []
  for (let i = classes.length - 1; i >= 0; i--) {
    const cls = classes[i] ?? ''
    const [variants, utility] = split(cls)
    const group = groupOf(utility)
    if (group === null) {
      kept.push(cls)
      continue
    }
    const key = variants + group
    if (taken.has(key)) {
      continue
    }
    taken.add(key)
    for (const covered of covers[group] ?? []) {
      taken.add(variants + covered)
    }
    kept.push(cls)
  }
  return kept.reverse().join(' ')
}
