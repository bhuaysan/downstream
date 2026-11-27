// Generates plausible, deduplicated search results around the query words.

import type { Indexer, SearchResult } from '../types'
import { buildName, randomVariant, releaseInfo, sizeFor, type Variant } from './releases'
import { hashString, type Rng } from './rng'
import {
  ageDays,
  canonical,
  norm,
  tagsOf,
  type Filter,
  type ParsedQuery,
  type Range,
  type ValueKey,
} from './searchQuery'

interface Slot {
  title: string
  kind: 'tv' | 'movie'
  season?: number
  episode?: number
  year?: number
  pack?: boolean
  variants: number
}

const fallbackTitles = [
  'Severance',
  'The Expanse',
  'Dune Part Two',
  'Slow Horses',
  'Blade Runner 2049',
]
const editions = ['EXTENDED', 'REMASTERED', 'IMAX', 'UNRATED', 'PROPER']

function slotsFor(rng: Rng, q: ParsedQuery, title: string): Slot[] {
  const slots: Slot[] = []
  if (q.season !== undefined && q.episode === undefined) {
    const episodes = rng.int(9, 12)
    for (let e = 1; e <= episodes; e++) {
      slots.push({ title, kind: 'tv', season: q.season, episode: e, variants: rng.int(5, 6) })
    }
    slots.push({ title, kind: 'tv', season: q.season, pack: true, variants: 4 })
  } else if (q.season !== undefined && q.episode !== undefined) {
    for (const e of [q.episode - 1, q.episode, q.episode + 1]) {
      if (e >= 1) {
        slots.push({
          title,
          kind: 'tv',
          season: q.season,
          episode: e,
          variants: e === q.episode ? 20 : 10,
        })
      }
    }
  } else {
    const year = q.year ?? rng.int(2008, 2024)
    slots.push({ title, kind: 'movie', year, variants: rng.int(45, 60) })
  }
  const near = [`${title}.Aftershow`, `${title}.Making.Of`, `Another.${title}`, `${title}.Unseen`]
  for (const name of near) {
    slots.push({
      title: name,
      kind: q.season === undefined ? 'movie' : 'tv',
      season: q.season,
      episode: q.episode,
      year: q.year,
      variants: 1,
    })
  }
  return slots
}

function categoryFor(kind: 'tv' | 'movie', v: Variant): string {
  const tier = v.resolution === '2160p' ? 'UHD' : 'HD'
  return `${kind === 'tv' ? 'TV' : 'Movies'} > ${v.source === 'HDTV' && v.resolution === '720p' ? 'SD' : tier}`
}

function pickIndexers(rng: Rng, indexers: Indexer[]): Indexer[] {
  const pool = [...indexers]
  const picked: Indexer[] = []
  const count = Math.min(pool.length, rng.int(1, 4))
  while (picked.length < count) {
    const [item] = pool.splice(Math.floor(rng.next() * pool.length), 1)
    if (item) {
      picked.push(item)
    }
  }
  return picked
}

function inRange(value: number, range: Range): boolean {
  return (range.min === null || value >= range.min) && (range.max === null || value <= range.max)
}

function valuesOf(result: SearchResult, key: ValueKey): string[] {
  const info = result.info
  const one = (v: string | null) => (v === null ? [] : [v])
  switch (key) {
    case 'res':
      return one(info.resolution)
    case 'source':
    case 'codec':
      return one(canonical(key, info[key]))
    case 'hdr':
    case 'audio':
      return tagsOf(key, info[key])
    case 'group':
      return one(info.group === null ? null : norm(info.group))
    case 'cat':
      return [norm(result.suggestedCategory)]
  }
}

/** Whether a result passes one local filter (docs/search-syntax.md). */
export function matches(result: SearchResult, filter: Filter, now: number): boolean {
  if ('range' in filter) {
    const value = filter.key === 'size' ? result.sizeBytes : ageDays(result.publishedAt, now)
    return inRange(value, filter.range)
  }
  const has = valuesOf(result, filter.key).some((v) => filter.values.includes(v))
  return filter.negated ? !has : has
}

export function generateResults(
  rng: Rng,
  q: ParsedQuery,
  indexers: Indexer[],
  rawQuery: string,
): SearchResult[] {
  if (indexers.length === 0 || /nothing/i.test(rawQuery)) {
    return []
  }
  const now = Date.now()
  const words = q.words.map((w) => w.charAt(0).toUpperCase() + w.slice(1))
  const title = words.length > 0 ? words.join('.') : rng.pick(fallbackTitles).replace(/ /g, '.')
  const results: SearchResult[] = []
  const seen = new Set<string>()
  for (const slot of slotsFor(rng, q, title)) {
    for (let i = 0; i < slot.variants; i++) {
      const v = randomVariant(rng, slot.kind)
      if (slot.kind === 'movie' && rng.chance(0.15)) {
        v.tag = rng.pick(editions)
      }
      const name = buildName(slot.title, slot, v, rng)
      if (seen.has(name)) {
        continue
      }
      seen.add(name)
      const published = now - rng.float(0.05, 420) * 86_400_000
      const hash = hashString(name)
      results.push({
        id: `r-${hash.toString(36)}`,
        title: name,
        sizeBytes: slot.pack ? sizeFor(rng, v, 'tv') * rng.int(8, 10) : sizeFor(rng, v, slot.kind),
        publishedAt: new Date(published).toISOString(),
        sources: pickIndexers(rng, indexers).map((idx) => ({
          indexerId: idx.id,
          indexerName: idx.name,
          grabs: rng.chance(0.1) ? null : rng.int(0, 900),
          publishedAt: new Date(published + rng.int(0, 90) * 60_000).toISOString(),
          detailsUrl: `https://${norm(idx.name)}.example/details/${hash.toString(16)}`,
          category: categoryFor(slot.kind, v),
        })),
        info: releaseInfo(v, slot),
        suggestedCategory: slot.kind === 'tv' ? 'TV' : 'Movies',
        alreadyDownloaded: hash % 11 === 0,
        inQueue: false,
      })
    }
  }
  // Like an indexer's page limit, the cap comes before the local filter:
  // the snapshot filters (and the facets count) what is left.
  return results.slice(0, 80)
}
