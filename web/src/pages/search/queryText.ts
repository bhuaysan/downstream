// Client-side reading of the query text: enough to colour it as you type,
// complete operator names and toggle facet operators. The daemon's parser
// (M4) is the authority; its problems come back in the search snapshot.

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
    values: ['720p', '1080p', '2160p'],
  },
  {
    name: 'source',
    example: 'source:bluray',
    description: 'Source',
    values: ['bluray', 'web-dl', 'webrip', 'hdtv', 'remux'],
  },
  {
    name: 'codec',
    example: 'codec:x265',
    description: 'Video codec',
    values: ['x264', 'x265', 'av1'],
  },
  { name: 'hdr', example: 'hdr:dv', description: 'HDR format', values: ['hdr10', 'dv', 'hlg'] },
  {
    name: 'audio',
    example: 'audio:atmos',
    description: 'Audio format',
    values: ['aac', 'ac3', 'dts', 'truehd', 'atmos'],
  },
  { name: 'size', example: 'size:<8gb', description: 'Size, with <, > or a range like 2gb-8gb' },
  { name: 'age', example: 'age:<7d', description: 'Age, in h, d or y' },
  {
    name: 'cat',
    example: 'cat:tv',
    description: 'Category',
    values: ['tv', 'movies', 'music', 'books'],
  },
  { name: 'group', example: 'group:NTb', description: 'Release group' },
  { name: 'indexer', example: 'indexer:kestrel', description: 'Only this indexer' },
  { name: 'season', example: 'season:2', description: 'Season number' },
  { name: 'ep', example: 'ep:5', description: 'Episode number' },
  { name: 'year', example: 'year:2017', description: 'Release year' },
  { name: 'imdb', example: 'imdb:tt3230854', description: 'IMDb id' },
]

const operatorNames = new Set(operators.map((o) => o.name))

export type TokenKind =
  'text' | 'space' | 'operator' | 'unknown-operator' | 'exclude' | 'phrase' | 'episode'

export interface Token {
  kind: TokenKind
  text: string
  start: number
}

/** Splits the query into coloured runs; the concatenated texts equal the input. */
export function tokenize(query: string): Token[] {
  const tokens: Token[] = []
  const re = /(\s+)|("[^"]*"?)|(\S+)/g
  for (const m of query.matchAll(re)) {
    const text = m[0]
    const start = m.index
    if (m[1] !== undefined) {
      tokens.push({ kind: 'space', text, start })
    } else if (m[2] !== undefined) {
      tokens.push({ kind: 'phrase', text, start })
    } else {
      tokens.push({ kind: classify(text), text, start })
    }
  }
  return tokens
}

function classify(word: string): TokenKind {
  if (word.length > 1 && word.startsWith('-')) {
    return 'exclude'
  }
  if (/^s\d{1,2}(e\d{1,3})?$/i.test(word)) {
    return 'episode'
  }
  const colon = word.indexOf(':')
  if (colon > 0) {
    return operatorNames.has(word.slice(0, colon).toLowerCase()) ? 'operator' : 'unknown-operator'
  }
  return 'text'
}

/** The word the caret is in, with its start offset. */
export function wordAt(query: string, caret: number): { word: string; start: number } {
  let start = caret
  while (start > 0 && !/\s/.test(query.charAt(start - 1))) {
    start--
  }
  return { word: query.slice(start, caret), start }
}

/**
 * The text that would complete the word at the caret: an operator name
 * ("re" -> "s:") or a known value ("res:10" -> "80p"). Empty when nothing fits.
 */
export function completionFor(query: string, caret: number): string {
  if (caret !== query.length) {
    return ''
  }
  const { word } = wordAt(query, caret)
  const lower = word.toLowerCase()
  if (lower.length === 0 || lower.startsWith('-')) {
    return ''
  }
  const colon = lower.indexOf(':')
  if (colon === -1) {
    const op = operators.find((o) => o.name.startsWith(lower) && o.name !== lower)
    return op ? `${op.name.slice(lower.length)}:` : ''
  }
  const op = operators.find((o) => o.name === lower.slice(0, colon))
  const typed = lower.slice(colon + 1)
  const value = op?.values?.find((v) => v.startsWith(typed) && v !== typed)
  return value ? value.slice(typed.length) : ''
}

/** Adds the operator to the query, or removes it when it is already there. */
export function toggleOperator(query: string, operator: string): string {
  const words = query.split(/\s+/).filter(Boolean)
  const has = words.some((w) => w.toLowerCase() === operator.toLowerCase())
  const next = has
    ? words.filter((w) => w.toLowerCase() !== operator.toLowerCase())
    : [...words, operator]
  return next.join(' ')
}

export function hasOperator(query: string, operator: string): boolean {
  return query.split(/\s+/).some((w) => w.toLowerCase() === operator.toLowerCase())
}

/** Operators and exclusions in the query, for the "remove a filter" list. */
export function activeFilters(query: string): string[] {
  return tokenize(query)
    .filter((t) => t.kind === 'operator' || t.kind === 'exclude')
    .map((t) => t.text)
}
