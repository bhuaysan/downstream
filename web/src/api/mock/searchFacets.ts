import type { Facet, SearchResult } from '../types'
import { GB } from './rng'
import { matches } from './searchResults'
import { ageDays, canonical, displayName, norm, tagsOf, type Filter } from './searchQuery'

interface Bucket {
  value: string
  operator: string
  test: (result: SearchResult, ageDays: number) => boolean
}

const sizeBuckets: Bucket[] = [
  { value: 'Under 1 GB', operator: 'size:<1gb', test: (r) => r.sizeBytes < GB },
  {
    value: '1 to 5 GB',
    operator: 'size:1gb-5gb',
    test: (r) => r.sizeBytes >= GB && r.sizeBytes < 5 * GB,
  },
  {
    value: '5 to 20 GB',
    operator: 'size:5gb-20gb',
    test: (r) => r.sizeBytes >= 5 * GB && r.sizeBytes < 20 * GB,
  },
  { value: 'Over 20 GB', operator: 'size:>20gb', test: (r) => r.sizeBytes >= 20 * GB },
]

const ageBuckets: Bucket[] = [
  { value: 'Last 24 hours', operator: 'age:<1d', test: (_, d) => d < 1 },
  { value: 'Last week', operator: 'age:<7d', test: (_, d) => d < 7 },
  { value: 'Last month', operator: 'age:<30d', test: (_, d) => d < 30 },
  { value: 'Older', operator: 'age:>30d', test: (_, d) => d >= 30 },
]

function countBy(items: (string | null)[]): [string, number][] {
  const counts = new Map<string, number>()
  for (const item of items) {
    if (item !== null) {
      counts.set(item, (counts.get(item) ?? 0) + 1)
    }
  }
  return [...counts].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
}

function valueFacet(
  key: Facet['key'],
  label: string,
  operator: string,
  items: (string | null)[],
): Facet {
  return {
    key,
    label,
    values: countBy(items).map(([value, count]) => ({
      value,
      count,
      operator: `${operator}:${operator === 'res' || operator === 'group' ? value : norm(value)}`,
    })),
  }
}

/**
 * A facet over canonical values (docs/search-syntax.md, Operators): "x264"
 * and "H.264" are one value, shown as "H.264" and selected with the first
 * accepted spelling.
 */
function canonicalFacet(
  key: Facet['key'],
  label: string,
  operator: 'source' | 'codec' | 'hdr' | 'audio',
  results: SearchResult[],
): Facet {
  const values = results.flatMap((r) => {
    const raw = r.info[operator]
    if (operator === 'source' || operator === 'codec') {
      const value = canonical(operator, raw)
      return value === null ? [] : [value]
    }
    return [...new Set(tagsOf(operator, raw))]
  })
  return {
    key,
    label,
    values: countBy(values).map(([value, count]) => ({
      value: displayName(value),
      count,
      operator: `${operator}:${value}`,
    })),
  }
}

function bucketFacet(
  key: Facet['key'],
  label: string,
  buckets: Bucket[],
  results: SearchResult[],
  now: number,
): Facet {
  return {
    key,
    label,
    values: buckets
      .map((b) => ({
        value: b.value,
        operator: b.operator,
        count: results.filter((r) => b.test(r, ageDays(r.publishedAt, now))).length,
      }))
      .filter((v) => v.count > 0),
  }
}

/** The filter key each facet leaves out of its own counts; null: none. */
const ownFilter: Record<Facet['key'], Filter['key'] | null> = {
  category: 'cat',
  resolution: 'res',
  source: 'source',
  codec: 'codec',
  hdr: 'hdr',
  audio: 'audio',
  group: 'group',
  indexer: null,
  size: 'size',
  age: 'age',
}

/**
 * Facets like the daemon's (docs/search.md, Facets): each facet counts the
 * results that pass every filter except its own positive values, so a
 * ticked value keeps its siblings. `results` are all results before the
 * local filter; negations of the facet's own key still apply.
 */
export function computeFacets(results: SearchResult[], filters: Filter[], now: number): Facet[] {
  const poolFor = (key: Facet['key']) =>
    results.filter((r) =>
      filters.every(
        (f) => (f.key === ownFilter[key] && !('negated' in f && f.negated)) || matches(r, f, now),
      ),
    )
  const facets = [
    valueFacet(
      'category',
      'Category',
      'cat',
      poolFor('category').map((r) => r.suggestedCategory),
    ),
    valueFacet(
      'resolution',
      'Resolution',
      'res',
      poolFor('resolution').map((r) => r.info.resolution),
    ),
    canonicalFacet('source', 'Source', 'source', poolFor('source')),
    canonicalFacet('codec', 'Codec', 'codec', poolFor('codec')),
    canonicalFacet('hdr', 'HDR', 'hdr', poolFor('hdr')),
    canonicalFacet('audio', 'Audio', 'audio', poolFor('audio')),
    valueFacet(
      'group',
      'Group',
      'group',
      poolFor('group').map((r) => r.info.group),
    ),
    valueFacet(
      'indexer',
      'Indexer',
      'indexer',
      poolFor('indexer').flatMap((r) => r.sources.map((s) => s.indexerName)),
    ),
    bucketFacet('size', 'Size', sizeBuckets, poolFor('size'), now),
    bucketFacet('age', 'Age', ageBuckets, poolFor('age'), now),
  ]
  return facets.filter((f) => f.values.length > 0)
}
