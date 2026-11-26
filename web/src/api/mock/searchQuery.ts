// A small stand-in for the daemon's query parser (internal/search Parse).
// It follows docs/search-syntax.md closely enough that the problem
// messages and spans are the daemon's; the filtering itself is rough.

import type { Indexer, QueryProblem } from '../types'
import { GB, KB, MB } from './rng'

export interface Range {
  min: number | null
  max: number | null
}

export type ValueKey = 'res' | 'source' | 'codec' | 'hdr' | 'audio' | 'group' | 'cat'

export type Filter =
  /** Matches when the result has one of `values` (none of them when negated). */
  { key: ValueKey; values: string[]; negated: boolean } | { key: 'size' | 'age'; range: Range }

export interface ParsedQuery {
  words: string[]
  filters: Filter[]
  problems: QueryProblem[]
  season: number | undefined
  episode: number | undefined
  year: number | undefined
  /** Indexer ids from `indexer:`; empty means every enabled indexer. */
  indexers: string[]
  /** Indexer ids from `-indexer:`. */
  excludedIndexers: string[]
}

/** What the parser needs to know about the daemon (Go: search.Env). */
export interface ParseEnv {
  indexers: Indexer[]
  categories: string[]
}

/** docs/search-syntax.md opnorm: lowercase, keep letters, digits and "+". */
export function norm(text: string): string {
  return text.toLowerCase().replace(/[^\p{L}\p{N}+]/gu, '')
}

const sizeUnits: Record<string, number> = {
  b: 1,
  k: KB,
  kb: KB,
  m: MB,
  mb: MB,
  g: GB,
  gb: GB,
  t: GB * 1024,
  tb: GB * 1024,
}
const ageUnits: Record<string, number> = { h: 1 / 24, d: 1, w: 7, m: 30, y: 365 }

function amount(text: string, kind: 'size' | 'age'): number | null {
  const m =
    kind === 'size' ? /^(\d+(?:\.\d+)?)([a-z]+)$/i.exec(text) : /^(\d+)([a-z]+)$/i.exec(text)
  const units = kind === 'size' ? sizeUnits : ageUnits
  const factor = m?.[2] === undefined ? undefined : units[m[2].toLowerCase()]
  return m?.[1] === undefined || factor === undefined ? null : Number(m[1]) * factor
}

type RangeResult = { range: Range } | { problem: 'number' | 'shape' | 'order' }

/** Parses ">2gb", "<=500mb" or "1gb-4gb" (docs/search-syntax.md, size: and age:). */
function parseRange(value: string, kind: 'size' | 'age'): RangeResult {
  const op = /^(<=|>=|<|>)/.exec(value)?.[0]
  if (op !== undefined) {
    const n = amount(value.slice(op.length), kind)
    if (n === null) {
      return { problem: 'number' }
    }
    return { range: op.startsWith('>') ? { min: n, max: null } : { min: null, max: n } }
  }
  const dash = value.indexOf('-')
  if (dash < 0) {
    return { problem: amount(value, kind) === null ? 'number' : 'shape' }
  }
  const lo = amount(value.slice(0, dash), kind)
  const hi = amount(value.slice(dash + 1), kind)
  if (lo === null || hi === null) {
    return { problem: 'number' }
  }
  return lo > hi ? { problem: 'order' } : { range: { min: lo, max: hi } }
}

const rangeMessages: Record<'size' | 'age', Record<'number' | 'shape' | 'order', string>> = {
  size: {
    number: 'size: needs a number with a unit, like 2GB.',
    shape: 'size: needs <, > or a range, like size:>2gb or size:1gb-4gb.',
    order: 'size: the first number must be the smaller one.',
  },
  age: {
    number: 'age: needs a number with a unit, like 7d.',
    shape: 'age: needs <, > or a range, like age:<7d or age:1d-7d.',
    order: 'age: the first number must be the smaller one.',
  },
}

/** Accepted spellings (after opnorm) to the canonical value. */
const valueTables: Record<'source' | 'codec' | 'hdr' | 'audio', Record<string, string>> = {
  source: {
    remux: 'remux',
    bluray: 'bluray',
    bdrip: 'bluray',
    brrip: 'bluray',
    bd: 'bluray',
    webdl: 'web-dl',
    web: 'web-dl',
    webrip: 'webrip',
    hdtv: 'hdtv',
    dvdrip: 'dvdrip',
    dvd: 'dvd',
    dvdr: 'dvd',
  },
  codec: {
    h264: 'h264',
    x264: 'h264',
    avc: 'h264',
    h265: 'h265',
    x265: 'h265',
    hevc: 'h265',
    av1: 'av1',
    xvid: 'xvid',
    mpeg2: 'mpeg2',
    vc1: 'vc1',
  },
  hdr: {
    dv: 'dv',
    dovi: 'dv',
    dolbyvision: 'dv',
    'hdr10+': 'hdr10+',
    hdr10plus: 'hdr10+',
    hdr10: 'hdr10',
    hdr: 'hdr',
    hlg: 'hlg',
  },
  audio: {
    aac: 'aac',
    ac3: 'ac3',
    dd: 'ac3',
    eac3: 'eac3',
    ddp: 'eac3',
    'dd+': 'eac3',
    dts: 'dts',
    dtshd: 'dts-hd',
    dtshdma: 'dts-hd',
    dtsma: 'dts-hd',
    dtsx: 'dtsx',
    truehd: 'truehd',
    atmos: 'atmos',
    flac: 'flac',
    opus: 'opus',
    mp3: 'mp3',
  },
}

const unknownValue: Record<'res' | 'source' | 'codec' | 'hdr' | 'audio', (v: string) => string> = {
  res: (v) => `"${v}" is not a resolution. Use 480p, 576p, 720p, 1080p or 2160p.`,
  source: (v) => `"${v}" is not a source. Use remux, bluray, web-dl, webrip, hdtv, dvdrip or dvd.`,
  codec: (v) => `"${v}" is not a codec. Use x264, x265, av1, xvid, mpeg2 or vc1.`,
  hdr: (v) => `"${v}" is not an HDR format. Use dv, hdr10+, hdr10, hdr or hlg.`,
  audio: (v) =>
    `"${v}" is not an audio format. Use aac, ac3, eac3, dts, dts-hd, truehd, atmos, flac, opus or mp3.`,
}

/** The first example of each operator in the overview table. */
const examples: Record<string, string> = {
  size: 'size:>2gb',
  age: 'age:<7d',
  cat: 'cat:tv',
  res: 'res:1080p',
  source: 'source:bluray',
  codec: 'codec:x265',
  hdr: 'hdr:dv',
  audio: 'audio:atmos',
  group: 'group:NTb',
  indexer: 'indexer:kestrel',
  season: 'season:2',
  ep: 'ep:5',
  imdb: 'imdb:tt3230854',
  year: 'year:2017',
}

const listOperators = new Set(['res', 'source', 'codec', 'hdr', 'audio', 'group', 'cat', 'indexer'])
const negatable = new Set([...listOperators])

/** Canonical resolutions of one res: item, or null when unknown. */
function resolutions(item: string): string[] | null {
  const v = item.toLowerCase()
  if (v === '4k' || v === 'uhd') {
    return ['2160p']
  }
  if (v === 'sd') {
    return ['480p', '576p']
  }
  const m = /^(480|576|720|1080|2160)p?$/.exec(v)
  return m?.[1] === undefined ? null : [`${m[1]}p`]
}

const catAliases = new Set([
  'movies',
  'movie',
  'tv',
  'uhd',
  '4k',
  'hd',
  'sd',
  'anime',
  'music',
  'audio',
  'audiobook',
  'audiobooks',
  'books',
  'ebook',
  'ebooks',
  'pc',
  'software',
  'console',
  'games',
  'xxx',
  'other',
])

interface Token {
  text: string
  start: number
  end: number
}

/**
 * Splits the query into tokens (docs/search-syntax.md, Tokenization): a
 * phrase or a quoted operator value runs to the next quote, everything
 * else to the next whitespace.
 */
function tokenize(query: string): Token[] {
  const tokens: Token[] = []
  let i = 0
  while (i < query.length) {
    if (/\s/.test(query.charAt(i))) {
      i++
      continue
    }
    const start = i
    let body = start
    if (
      query.charAt(body) === '-' &&
      body + 1 < query.length &&
      !/\s/.test(query.charAt(body + 1))
    ) {
      body++
    }
    // A quote is special only at the start of the token or of an operator
    // value, as in web/src/pages/search/queryText.ts; elsewhere it is a
    // literal character.
    const op = /^[a-z]+:"/i.exec(query.slice(body))
    const quote = query.charAt(body) === '"' ? body : op ? body + op[0].length - 1 : -1
    if (quote >= 0) {
      const close = query.indexOf('"', quote + 1)
      i = close < 0 ? query.length : close + 1
    } else {
      while (i < query.length && !/\s/.test(query.charAt(i))) {
        i++
      }
    }
    tokens.push({ text: query.slice(start, i), start, end: i })
  }
  return tokens
}

function splitWords(text: string): string[] {
  return text
    .toLowerCase()
    .split(/[^\p{L}\p{N}]+/u)
    .filter((w) => w !== '')
}

export function parseQuery(query: string, env: ParseEnv): ParsedQuery {
  const parsed: ParsedQuery = {
    words: [],
    filters: [],
    problems: [],
    season: undefined,
    episode: undefined,
    year: undefined,
    indexers: [],
    excludedIndexers: [],
  }
  let imdb: string | undefined
  for (const token of tokenize(query)) {
    const negated = token.text.startsWith('-')
    const body = negated ? token.text.slice(1) : token.text
    const problem = (message: string, start = token.start, end = token.end) => {
      parsed.problems.push({ start, end, message })
    }
    // A part with a problem counts as free text; a negated one is an
    // excluded word, which the mock does not search for.
    const asText = (text = body) => {
      if (!negated) {
        parsed.words.push(...splitWords(text))
      }
    }

    if (body.startsWith('"')) {
      const closed = body.length > 1 && body.endsWith('"')
      if (!closed) {
        problem('Missing closing quote.', token.start, query.length)
      }
      asText(body.slice(1, closed ? -1 : undefined))
      continue
    }

    const marker = /^s(\d{1,4})(?:e(\d{1,4}))?$/i.exec(body)
    if (marker?.[1] !== undefined) {
      if (negated) {
        problem(`${body} cannot be negated.`)
        continue
      }
      const season = Number(marker[1])
      const episode = marker[2] === undefined ? undefined : Number(marker[2])
      if (parsed.season !== undefined && parsed.season !== season) {
        problem(`season: is already set to ${String(parsed.season)}.`)
      } else if (
        episode !== undefined &&
        parsed.episode !== undefined &&
        parsed.episode !== episode
      ) {
        problem(`ep: is already set to ${String(parsed.episode)}.`)
      } else {
        parsed.season = season
        parsed.episode = episode ?? parsed.episode
      }
      continue
    }

    const colon = body.indexOf(':')
    if (colon <= 0) {
      asText()
      continue
    }
    const name = body.slice(0, colon).toLowerCase()
    const rawValue = body.slice(colon + 1)
    if (!(name in examples)) {
      problem(`"${name}" is not an operator. Searching for it as text.`)
      asText()
      continue
    }
    const quoted = rawValue.startsWith('"')
    const quoteClosed = quoted && rawValue.length > 1 && rawValue.endsWith('"')
    if (quoted && !quoteClosed) {
      problem('Missing closing quote.', token.start, query.length)
    }
    const value = quoted ? rawValue.slice(1, quoteClosed ? -1 : undefined) : rawValue
    const items =
      !quoted && listOperators.has(name)
        ? value.split(',').filter((v) => v !== '')
        : value === ''
          ? []
          : [value]
    if (items.length === 0) {
      const end = quoted && !quoteClosed ? query.length : token.end
      problem(`${name}: needs a value, like ${examples[name] ?? name}.`, token.start, end)
      continue
    }
    if (negated && !negatable.has(name)) {
      problem(
        name === 'size' || name === 'age'
          ? `${name}: cannot be negated. Use ${name}:< or ${name}:> instead.`
          : `${name}: cannot be negated.`,
      )
      continue
    }

    // A bad item of a real list gets its own span (docs/search-syntax.md,
    // Problems and offsets); otherwise the whole token.
    const isList = !quoted && value.includes(',')
    const valueStart = token.start + (negated ? 1 : 0) + colon + 1
    const itemProblem = (item: string, message: string) => {
      if (isList) {
        const at = query.indexOf(item, valueStart)
        problem(message, at, at + item.length)
        asText(item)
      } else {
        problem(message)
        asText()
      }
    }

    switch (name) {
      case 'size':
      case 'age': {
        const result = parseRange(value, name)
        if ('range' in result) {
          parsed.filters.push({ key: name, range: result.range })
        } else {
          problem(rangeMessages[name][result.problem])
          asText()
        }
        break
      }
      case 'res':
      case 'source':
      case 'codec':
      case 'hdr':
      case 'audio': {
        const values: string[] = []
        for (const item of items) {
          const known = name === 'res' ? undefined : valueTables[name][norm(item)]
          const found = name === 'res' ? resolutions(item) : known === undefined ? null : [known]
          if (found === null) {
            itemProblem(item, unknownValue[name](item))
          } else {
            values.push(...found)
          }
        }
        if (values.length > 0) {
          parsed.filters.push({ key: name, values, negated })
        }
        break
      }
      case 'group':
        parsed.filters.push({ key: 'group', values: items.map(norm), negated })
        break
      case 'cat': {
        const values: string[] = []
        for (const item of items) {
          const own = env.categories.find((c) => norm(c) !== '' && norm(c) === norm(item))
          if (own !== undefined) {
            values.push(norm(own))
          } else if (/^\d{1,9}$/.test(item) || catAliases.has(item.toLowerCase())) {
            // Newznab ids and aliases are sent to the indexers; the mock
            // does not filter by them.
          } else {
            itemProblem(
              item,
              `"${item}" is not a category. Try cat:movies, cat:tv or a category from Settings.`,
            )
          }
        }
        if (values.length > 0) {
          parsed.filters.push({ key: 'cat', values, negated })
        }
        break
      }
      case 'indexer':
        for (const item of items) {
          const match = env.indexers.find((i) => i.id === item || norm(i.name) === norm(item))
          if (match === undefined) {
            itemProblem(item, `"${item}" is not an enabled indexer.`)
          } else {
            ;(negated ? parsed.excludedIndexers : parsed.indexers).push(match.id)
          }
        }
        break
      case 'season':
      case 'ep': {
        if (!/^\d{1,4}$/.test(value)) {
          problem(`${name}: needs a number, like ${examples[name] ?? name}.`)
          asText()
          break
        }
        const n = Number(value)
        const current = name === 'season' ? parsed.season : parsed.episode
        if (current !== undefined && current !== n) {
          problem(`${name}: is already set to ${String(current)}.`)
        } else if (name === 'season') {
          parsed.season = n
        } else {
          parsed.episode = n
        }
        break
      }
      case 'imdb': {
        const digits = /^(?:tt)?(\d{7,8})$/i.exec(value)?.[1]
        if (digits === undefined) {
          problem('imdb: needs an IMDb id, like imdb:tt3230854.')
          asText()
        } else if (imdb !== undefined && imdb !== digits) {
          problem(`imdb: is already set to tt${imdb}.`)
        } else {
          imdb = digits
        }
        break
      }
      case 'year': {
        if (!/^(19|20)\d{2}$/.test(value)) {
          problem('year: needs a year, like year:2017.')
          asText()
        } else if (parsed.year !== undefined && parsed.year !== Number(value)) {
          problem(`year: is already set to ${String(parsed.year)}.`)
        } else {
          parsed.year = Number(value)
        }
        break
      }
    }
  }
  // Problems are sorted by start; equal starts keep query order.
  parsed.problems.sort((a, b) => a.start - b.start)
  return parsed
}

/** Age in days of a result; Infinity when it has no post date. */
export function ageDays(publishedAt: string | null, now: number): number {
  return publishedAt === null ? Infinity : (now - Date.parse(publishedAt)) / 86_400_000
}

/** The canonical HDR or audio values a release name part carries. */
export function tagsOf(key: 'hdr' | 'audio', text: string | null): string[] {
  if (text === null) {
    return []
  }
  const table = valueTables[key]
  // "DDP5.1" carries ddp, "HDR10" is hdr10: try the part, then without
  // its channel digits.
  return text.split(/[.\s_]+/).flatMap((part) => {
    const p = norm(part)
    const value = table[p] ?? table[p.replace(/\d+$/, '')]
    return value === undefined ? [] : [value]
  })
}

/** The canonical source or codec of a release name part. */
export function canonical(key: 'source' | 'codec', text: string | null): string | null {
  return text === null ? null : (valueTables[key][norm(text)] ?? null)
}

/** How the daemon shows each canonical value (docs/search-syntax.md tables). */
const displayNames: Record<string, string> = {
  remux: 'Remux',
  bluray: 'BluRay',
  'web-dl': 'WEB-DL',
  webrip: 'WEBRip',
  hdtv: 'HDTV',
  dvdrip: 'DVDRip',
  dvd: 'DVD',
  h264: 'H.264',
  h265: 'H.265',
  av1: 'AV1',
  xvid: 'XviD',
  mpeg2: 'MPEG-2',
  vc1: 'VC-1',
  dv: 'DV',
  'hdr10+': 'HDR10+',
  hdr10: 'HDR10',
  hdr: 'HDR',
  hlg: 'HLG',
  aac: 'AAC',
  ac3: 'AC3',
  eac3: 'EAC3',
  dts: 'DTS',
  'dts-hd': 'DTS-HD MA',
  dtsx: 'DTS:X',
  truehd: 'TrueHD',
  atmos: 'Atmos',
  flac: 'FLAC',
  opus: 'Opus',
  mp3: 'MP3',
}

export function displayName(value: string): string {
  return displayNames[value] ?? value
}
