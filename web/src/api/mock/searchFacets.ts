import type { Facet, SearchResult } from '../types'
import { GB } from './rng'
import { norm } from './searchQuery'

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

function bucketFacet(
  key: Facet['key'],
  label: string,
  buckets: Bucket[],
  results: SearchResult[],
): Facet {
  const now = Date.now()
  return {
    key,
    label,
    values: buckets
      .map((b) => ({
        value: b.value,
        operator: b.operator,
        count: results.filter((r) => b.test(r, (now - Date.parse(r.publishedAt)) / 86_400_000))
          .length,
      }))
      .filter((v) => v.count > 0),
  }
}

/** Facets over exactly the results that are visible. */
export function computeFacets(results: SearchResult[]): Facet[] {
  const facets = [
    valueFacet(
      'category',
      'Category',
      'cat',
      results.map((r) => r.suggestedCategory),
    ),
    valueFacet(
      'resolution',
      'Resolution',
      'res',
      results.map((r) => r.info.resolution),
    ),
    valueFacet(
      'source',
      'Source',
      'source',
      results.map((r) => r.info.source),
    ),
    valueFacet(
      'codec',
      'Codec',
      'codec',
      results.map((r) => r.info.codec),
    ),
    valueFacet(
      'hdr',
      'HDR',
      'hdr',
      results.map((r) => r.info.hdr),
    ),
    valueFacet(
      'audio',
      'Audio',
      'audio',
      results.map((r) => r.info.audio),
    ),
    valueFacet(
      'group',
      'Group',
      'group',
      results.map((r) => r.info.group),
    ),
    valueFacet(
      'indexer',
      'Indexer',
      'indexer',
      results.flatMap((r) => r.sources.map((s) => s.indexerName)),
    ),
    bucketFacet('size', 'Size', sizeBuckets, results),
    bucketFacet('age', 'Age', ageBuckets, results),
  ]
  return facets.filter((f) => f.values.length > 0)
}
