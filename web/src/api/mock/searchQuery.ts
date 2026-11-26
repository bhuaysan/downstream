// A tiny stand-in for the real query parser: enough to show operators,
// problems and free text in the UI.

import type { QueryProblem } from '../types'
import { GB, KB, MB } from './rng'

export interface Range {
  min: number | null
  max: number | null
}

export type Filter =
  | {
      key: 'res' | 'source' | 'codec' | 'hdr' | 'audio' | 'group' | 'indexer' | 'cat'
      value: string
    }
  | { key: 'size' | 'age'; range: Range }

export interface ParsedQuery {
  words: string[]
  filters: Filter[]
  problems: QueryProblem[]
  season: number | undefined
  episode: number | undefined
  year: number | undefined
}

export function norm(text: string): string {
  return text.toLowerCase().replace(/[^a-z0-9.+]/g, '')
}

const sizeUnits: Record<string, number> = { kb: KB, mb: MB, gb: GB, tb: GB * 1024 }
const ageUnits: Record<string, number> = { h: 1 / 24, d: 1, w: 7, m: 30, y: 365 }

function amount(text: string, units: Record<string, number>): number | null {
  const m = /^(\d+(?:\.\d+)?)([a-z]+)$/.exec(text.toLowerCase())
  const factor = m?.[2] === undefined ? undefined : units[m[2]]
  return m?.[1] === undefined || factor === undefined ? null : Number(m[1]) * factor
}

/** Parses ">2gb", "<500mb" or "1gb-4gb". Returns null when it is not a range. */
export function parseRange(value: string, units: Record<string, number>): Range | null {
  const op = value.startsWith('>') || value.startsWith('<') ? value[0] : null
  if (op) {
    const n = amount(value.slice(1), units)
    return n === null ? null : op === '>' ? { min: n, max: null } : { min: null, max: n }
  }
  const [from = '', to = ''] = value.split('-')
  const lo = amount(from, units)
  const hi = amount(to, units)
  return lo === null || hi === null ? null : { min: lo, max: hi }
}

const valueOperators = [
  'res',
  'source',
  'codec',
  'hdr',
  'audio',
  'group',
  'indexer',
  'cat',
] as const
type ValueOperator = (typeof valueOperators)[number]

function isValueOperator(key: string): key is ValueOperator {
  return (valueOperators as readonly string[]).includes(key)
}

export function parseQuery(query: string): ParsedQuery {
  const parsed: ParsedQuery = {
    words: [],
    filters: [],
    problems: [],
    season: undefined,
    episode: undefined,
    year: undefined,
  }
  for (const match of query.matchAll(/\S+/g)) {
    const token = match[0]
    const start = match.index
    const problem = (message: string) => {
      parsed.problems.push({ start, end: start + token.length, message })
    }
    const colon = token.indexOf(':')
    const key = colon > 0 ? token.slice(0, colon).toLowerCase() : ''
    const value = colon > 0 ? token.slice(colon + 1) : ''
    const se = /^s(\d{1,2})(?:e(\d{1,3}))?$/i.exec(token)
    if (key === 'res') {
      if (/^(480|576|720|1080|2160)p$/i.test(value)) {
        parsed.filters.push({ key, value: value.toLowerCase() })
      } else {
        problem(`"${value}" is not a resolution. Use 480p, 720p, 1080p or 2160p.`)
      }
    } else if (key === 'size' || key === 'age') {
      const range = parseRange(value, key === 'size' ? sizeUnits : ageUnits)
      if (range) {
        parsed.filters.push({ key, range })
      } else if (key === 'size') {
        problem(`"${value}" is not a size. Try size:>2gb, size:<500mb or size:1gb-4gb.`)
      } else {
        problem(`"${value}" is not an age. Try age:<7d, age:>30d or age:1d-7d.`)
      }
    } else if (isValueOperator(key) && value !== '') {
      parsed.filters.push({ key, value: norm(value) })
    } else if (se?.[1] !== undefined) {
      parsed.season = Number(se[1])
      parsed.episode = se[2] === undefined ? undefined : Number(se[2])
    } else if (/^(19|20)\d{2}$/.test(token)) {
      parsed.year = Number(token)
    } else if (!token.startsWith('-')) {
      parsed.words.push(...token.split(/[:._]+/).filter((w) => w !== ''))
    }
  }
  return parsed
}

/** Age in days of a result; Infinity when it has no post date. */
export function ageDays(publishedAt: string | null, now: number): number {
  return publishedAt === null ? Infinity : (now - Date.parse(publishedAt)) / 86_400_000
}
