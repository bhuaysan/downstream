// Client-side reading of the query text: enough to colour it as you type,
// complete operator names and toggle facet operators. The daemon's parser
// is the authority (docs/search-syntax.md); its problems come back in the
// search snapshot.

export interface Operator {
  name: string
  example: string
  description: string
  values?: string[]
}

export const operators: Operator[] = [
  {
    name: 'res',
    example: 'res:1080p',
    description: 'Resolution',
    values: ['480p', '576p', '720p', '1080p', '2160p'],
  },
  {
    name: 'source',
    example: 'source:bluray',
    description: 'Source',
    values: ['remux', 'bluray', 'web-dl', 'webrip', 'hdtv', 'dvdrip', 'dvd'],
  },
  {
    name: 'codec',
    example: 'codec:h265',
    description: 'Video codec',
    values: ['h264', 'h265', 'av1', 'xvid', 'mpeg2', 'vc1'],
  },
  {
    name: 'hdr',
    example: 'hdr:dv',
    description: 'HDR format',
    values: ['dv', 'hdr10+', 'hdr10', 'hdr', 'hlg'],
  },
  {
    name: 'audio',
    example: 'audio:atmos',
    description: 'Audio format',
    values: ['aac', 'ac3', 'eac3', 'dts', 'dts-hd', 'truehd', 'atmos', 'flac', 'opus', 'mp3'],
  },
  { name: 'size', example: 'size:>2gb', description: 'Size, with <, > or a range like 1gb-4gb' },
  { name: 'age', example: 'age:<7d', description: 'Age, in h, d, w, m or y' },
  {
    name: 'cat',
    example: 'cat:tv',
    description: 'Category',
    values: [
      'movies',
      'tv',
      'uhd',
      'hd',
      'sd',
      'anime',
      'music',
      'audiobook',
      'books',
      'pc',
      'console',
      'xxx',
      'other',
    ],
  },
  { name: 'group', example: 'group:NTb', description: 'Release group' },
  { name: 'indexer', example: 'indexer:kestrel', description: 'Only ask this indexer' },
  { name: 'season', example: 'season:2', description: 'Season number' },
  { name: 'ep', example: 'ep:5', description: 'Episode number' },
  { name: 'imdb', example: 'imdb:tt3230854', description: 'IMDb id' },
  { name: 'year', example: 'year:2017', description: 'Release year' },
]

const operatorNames = new Set(operators.map((o) => o.name))

export type TokenKind =
  'text' | 'space' | 'operator' | 'unknown-operator' | 'exclude' | 'phrase' | 'episode'

export interface Token {
  kind: TokenKind
  text: string
  start: number
}

const space = /\s/

/**
 * Splits the query into coloured runs, following docs/search-syntax.md
 * (Tokenization): a phrase (also negated) or an operator with a quoted value
 * runs to the closing quote, whitespace included; everything else runs to
 * the next whitespace. The concatenated texts equal the input, and `start`
 * is a JS string index, like the daemon's problem offsets.
 */
export function tokenize(query: string): Token[] {
  const tokens: Token[] = []
  let i = 0
  while (i < query.length) {
    const start = i
    if (space.test(query.charAt(i))) {
      while (i < query.length && space.test(query.charAt(i))) {
        i++
      }
      tokens.push({ kind: 'space', text: query.slice(start, i), start })
      continue
    }
    i = tokenEnd(query, start)
    const text = query.slice(start, i)
    tokens.push({ kind: classify(text), text, start })
  }
  return tokens
}

/** Where the token that starts at `start` (not whitespace) ends. */
function tokenEnd(query: string, start: number): number {
  let body = start
  if (
    query.charAt(body) === '-' &&
    body + 1 < query.length &&
    !space.test(query.charAt(body + 1))
  ) {
    body++
  }
  // A quote is special only at the start of the token or of an operator value.
  const op = /^[a-z]+:"/i.exec(query.slice(body))
  const quote = query.charAt(body) === '"' ? body : op ? body + op[0].length - 1 : -1
  if (quote >= 0) {
    const close = query.indexOf('"', quote + 1)
    return close < 0 ? query.length : close + 1
  }
  let end = body
  while (end < query.length && !space.test(query.charAt(end))) {
    end++
  }
  return end
}

function classify(token: string): TokenKind {
  if (token.length > 1 && token.startsWith('-')) {
    return 'exclude'
  }
  if (token.startsWith('"')) {
    return 'phrase'
  }
  if (/^s\d{1,4}(e\d{1,4})?$/i.test(token)) {
    return 'episode'
  }
  const name = /^([a-z]+):/i.exec(token)?.[1]
  if (name !== undefined) {
    return operatorNames.has(name.toLowerCase()) ? 'operator' : 'unknown-operator'
  }
  return 'text'
}

/**
 * The text that would complete the token at the caret: an operator name
 * ("re" -> "s:") or a known value ("res:10" -> "80p", also after a comma in
 * a list). Empty when nothing fits, and inside quotes.
 */
export function completionFor(query: string, caret: number): string {
  if (caret !== query.length) {
    return ''
  }
  const last = tokenize(query).at(-1)
  if (!last || last.kind === 'space') {
    return ''
  }
  const lower = last.text.toLowerCase()
  if (lower.startsWith('-') || lower.includes('"')) {
    return ''
  }
  const colon = lower.indexOf(':')
  if (colon === -1) {
    const op = operators.find((o) => o.name.startsWith(lower) && o.name !== lower)
    return op ? `${op.name.slice(lower.length)}:` : ''
  }
  const op = operators.find((o) => o.name === lower.slice(0, colon))
  const typed =
    lower
      .slice(colon + 1)
      .split(',')
      .at(-1) ?? ''
  const value = op?.values?.find((v) => v.startsWith(typed) && v !== typed)
  return value ? value.slice(typed.length) : ''
}

function terms(query: string): string[] {
  return tokenize(query)
    .filter((t) => t.kind !== 'space')
    .map((t) => t.text)
}

/** Adds the operator to the query, or removes it when it is already there. */
export function toggleOperator(query: string, operator: string): string {
  const words = terms(query)
  const same = (w: string) => w.toLowerCase() === operator.toLowerCase()
  const next = words.some(same) ? words.filter((w) => !same(w)) : [...words, operator]
  return next.join(' ')
}

/** Operators and exclusions in the query, for the "remove a filter" list. */
export function activeFilters(query: string): string[] {
  return tokenize(query)
    .filter((t) => t.kind === 'operator' || t.kind === 'exclude')
    .map((t) => t.text)
}

/** Removes every operator token whose name is `name` (`cat`, `size`). */
function withoutOperator(query: string, name: string): string {
  return terms(query)
    .filter((w) => !w.toLowerCase().startsWith(`${name}:`))
    .join(' ')
}

/** Replaces every `name:` token with the given ones (none removes them). */
export function setOperator(query: string, name: string, next: string[]): string {
  return [...terms(withoutOperator(query, name)), ...next].join(' ')
}

/** Operator tokens of one name in the query, as typed (`res:1080p`). */
function operatorsOf(query: string, name: string): string[] {
  return terms(query).filter((w) => w.toLowerCase().startsWith(`${name}:`))
}

/** `opnorm` of docs/search-syntax.md: lowercase, letters, digits and `+`. */
export function opnorm(value: string): string {
  return value.toLowerCase().replace(/[^\p{L}\p{Nd}+]/gu, '')
}

const gbNumber = /^(\d+(?:\.\d+)?)gb?$/i

export interface SizeRange {
  min: string
  max: string
  /** The size tokens the range was read from; others are left alone. */
  tokens: string[]
}

/**
 * The size range in GB that the filter column shows: from `size:>N`,
 * `size:>=N`, `size:<N`, `size:<=N` and `size:N-M` written in GB. Other
 * units or forms are not shown and stay in the query untouched.
 */
export function readSizeRange(query: string): SizeRange {
  const out: SizeRange = { min: '', max: '', tokens: [] }
  for (const token of operatorsOf(query, 'size')) {
    const value = token.slice('size:'.length)
    const range = /^([^-]+)-([^-]+)$/.exec(value)
    if (range) {
      const lo = gbNumber.exec(range[1] ?? '')?.[1]
      const hi = gbNumber.exec(range[2] ?? '')?.[1]
      if (lo && hi) {
        out.min = lo
        out.max = hi
        out.tokens.push(token)
      }
      continue
    }
    const bound = /^([<>])=?(.+)$/.exec(value)
    const n = gbNumber.exec(bound?.[2] ?? '')?.[1]
    if (bound && n) {
      if (bound[1] === '>') {
        out.min = n
      } else {
        out.max = n
      }
      out.tokens.push(token)
    }
  }
  return out
}

/** A typed size in GB, or null when it is not a plain decimal number. */
export function parseGb(text: string): string | null {
  const t = text.trim().replace(',', '.')
  return /^\d+(\.\d+)?$/.test(t) ? t : null
}

/**
 * Replaces the size tokens the range was read from with a GB range;
 * empty ends are left out. Size tokens in other units stay.
 */
export function setSizeRange(query: string, read: SizeRange, min: string, max: string): string {
  const next: string[] = []
  if (min) {
    next.push(`size:>${min}gb`)
  }
  if (max) {
    next.push(`size:<${max}gb`)
  }
  return [...terms(query).filter((w) => !read.tokens.includes(w)), ...next].join(' ')
}

function splitOperator(token: string): { name: string; values: string[] } {
  const colon = token.indexOf(':')
  const name = token.slice(0, colon).toLowerCase()
  const value = token.slice(colon + 1)
  // A quoted value is one item (docs/search-syntax.md, Lists).
  const values = value.startsWith('"') ? [value] : value.split(',').filter((v) => v !== '')
  return { name, values }
}

/**
 * The values of one value operator in the query, lists split
 * (`res:1080p,2160p res:720p` → 1080p, 2160p, 720p), as typed.
 */
export function operatorValues(query: string, name: string): string[] {
  return operatorsOf(query, name).flatMap((t) => splitOperator(t).values)
}

// Spellings that mean the same value, after opnorm (docs/search-syntax.md,
// the value tables of res:, source:, codec:, hdr: and audio:).
const aliases: Record<string, Record<string, string>> = {
  res: { '4k': '2160', uhd: '2160' },
  source: { bdrip: 'bluray', brrip: 'bluray', bd: 'bluray', web: 'webdl', dvdr: 'dvd' },
  codec: { x264: 'h264', avc: 'h264', x265: 'h265', hevc: 'h265' },
  hdr: { dovi: 'dv', dolbyvision: 'dv', hdr10plus: 'hdr10+' },
  audio: { dd: 'ac3', ddp: 'eac3', 'dd+': 'eac3', dtshdma: 'dtshd', dtsma: 'dtshd' },
}

/** The form two values of an operator are compared in. */
function canonical(name: string, value: string): string {
  // age and size values carry the comparison (`<30d` is not `>30d`), which
  // opnorm would strip; their text is compared as written, in lower case.
  if (name === 'age' || name === 'size') {
    return value.toLowerCase()
  }
  let v = opnorm(value)
  if (name === 'res') {
    v = v.replace(/p$/, '')
  }
  return aliases[name]?.[v] ?? v
}

/**
 * Whether a facet operator (`res:1080p`) is in the query, also inside a
 * list or in another accepted spelling (`res:1080`, `codec:x265`).
 */
export function hasValue(query: string, operator: string): boolean {
  const { name, values } = splitOperator(operator)
  const want = canonical(name, values[0] ?? '')
  return operatorValues(query, name).some((v) => canonical(name, v) === want)
}

/** Values of a negated operator (`-indexer:kestrel` → kestrel). */
export function negatedValues(query: string, name: string): string[] {
  return terms(query)
    .filter((w) => w.toLowerCase().startsWith(`-${name}:`))
    .flatMap((w) => splitOperator(w.slice(1)).values)
}

/** Removes every negated `-name:` token. */
export function withoutNegated(query: string, name: string): string {
  return terms(query)
    .filter((w) => !w.toLowerCase().startsWith(`-${name}:`))
    .join(' ')
}

/**
 * Adds a facet operator, or removes its value when it is there: from a
 * list it drops just that item, and a token left empty goes away.
 */
export function toggleValue(query: string, operator: string): string {
  const { name, values } = splitOperator(operator)
  if (!hasValue(query, operator)) {
    // A second value joins the first token as a list (res:1080p,2160p),
    // unless that token holds a quoted value.
    const words = terms(query)
    const at = words.findIndex((w) => w.toLowerCase().startsWith(`${name}:`) && !w.includes('"'))
    const first = words[at]
    if (first === undefined) {
      return [...words, operator].join(' ')
    }
    words[at] = `${first},${values[0] ?? ''}`
    return words.join(' ')
  }
  const want = canonical(name, values[0] ?? '')
  return terms(query)
    .flatMap((t) => {
      if (!t.toLowerCase().startsWith(`${name}:`)) {
        return [t]
      }
      const rest = splitOperator(t).values.filter((v) => canonical(name, v) !== want)
      return rest.length > 0 ? [`${t.slice(0, t.indexOf(':'))}:${rest.join(',')}`] : []
    })
    .join(' ')
}
