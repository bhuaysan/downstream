// The life of a mock search: indexers answer one by one and each answer
// emits a search.snapshot event.

import { ApiError } from '../client'
import type { Indexer, SearchResult, SearchSnapshot, SearchSort } from '../types'
import { computeFacets } from './searchFacets'
import { ageDays, parseQuery } from './searchQuery'
import { generateResults, matches } from './searchResults'
import { createRng, hashString } from './rng'
import { newId, type IndexerRun, type MockContext, type SearchRun } from './state'

const TIMEOUT_MS = 4000

// Texts from internal/api/search.go.
export const msgSearchExpired = 'This search has expired. Run it again.'
const msgEmptyQuery = 'Type something to search for.'
const msgNoIndexer = 'Add an indexer in Settings to search.'

function delayFor(indexerId: string): number {
  switch (indexerId) {
    case 'idx-altitude':
      return 350
    case 'idx-kestrel':
      return 650
    case 'idx-nordlicht':
      return 2500
    case 'idx-brackwater':
      return TIMEOUT_MS
    default:
      return 600
  }
}

function sortResults(results: SearchResult[], sort: SearchSort): SearchResult[] {
  const grabs = (r: SearchResult) => r.sources.reduce((sum, s) => sum + (s.grabs ?? 0), 0)
  switch (sort) {
    case 'age': {
      // Newest first; results without a date last (Infinity - Infinity is NaN).
      const now = Date.now()
      return [...results].sort(
        (a, b) => ageDays(a.publishedAt, now) - ageDays(b.publishedAt, now) || 0,
      )
    }
    case 'size':
      return [...results].sort((a, b) => b.sizeBytes - a.sizeBytes)
    case 'grabs':
      return [...results].sort((a, b) => grabs(b) - grabs(a))
    case 'relevance':
      return results
  }
}

export function snapshotOf(ctx: MockContext, run: SearchRun): SearchSnapshot {
  const done = new Set([...run.indexers].filter(([, r]) => r.state === 'done').map(([id]) => id))
  const now = Date.now()
  // Results from finished indexers; the visible ones also pass the filter.
  const answered: SearchResult[] = []
  for (const result of run.results) {
    const sources = result.sources.filter((s) => done.has(s.indexerId))
    if (sources.length > 0) {
      answered.push({ ...result, sources, inQueue: ctx.state.grabbed.has(result.id) })
    }
  }
  const visible = answered.filter((r) => run.filters.every((f) => matches(r, f, now)))
  const results = sortResults(visible, run.sort)
  const snapshot: SearchSnapshot = {
    id: run.id,
    query: run.query,
    sort: run.sort,
    revision: 0,
    running: [...run.indexers.values()].some((r) => r.state === 'searching'),
    indexers: ctx.state.indexers
      .filter((idx) => run.indexers.has(idx.id))
      .map((idx) => {
        const r = run.indexers.get(idx.id)
        return {
          indexerId: idx.id,
          indexerName: idx.name,
          state: r?.state ?? 'searching',
          resultCount:
            r?.state === 'done'
              ? visible.filter((v) => v.sources.some((s) => s.indexerId === idx.id)).length
              : 0,
          error: r?.error ?? null,
          durationMs: r?.durationMs ?? null,
        }
      }),
    results,
    facets: computeFacets(answered, run.filters, now),
    problems: run.problems,
  }
  // The revision grows only when the snapshot changed, so a GET never
  // outranks a newer event snapshot (docs/ui-integration.md, U7).
  const key = JSON.stringify(snapshot)
  if (key !== run.lastKey) {
    run.lastKey = key
    run.revision++
  }
  snapshot.revision = run.revision
  return snapshot
}

function outcome(ctx: MockContext, indexer: Indexer, retry: boolean): IndexerRun {
  if (indexer.id === 'idx-brackwater') {
    return { state: 'timeout', error: `${indexer.name} timed out after 15 s.`, durationMs: 15000 }
  }
  // internal/search/errors.go Message for indexer.ErrUnreachable.
  if (ctx.state.scenario === 'indexer-failing' && indexer.id === 'idx-kestrel' && !retry) {
    return { state: 'failed', error: `Could not reach ${indexer.name}.`, durationMs: 120 }
  }
  return { state: 'done', error: null, durationMs: delayFor(indexer.id) }
}

function runIndexer(ctx: MockContext, run: SearchRun, indexer: Indexer): void {
  const retry = run.indexers.has(indexer.id)
  run.indexers.set(indexer.id, { state: 'searching', error: null, durationMs: null })
  setTimeout(() => {
    run.indexers.set(indexer.id, outcome(ctx, indexer, retry))
    ctx.emit({ type: 'search.snapshot', data: snapshotOf(ctx, run) })
  }, delayFor(indexer.id))
}

export function startRun(ctx: MockContext, rawQuery: string, sort: SearchSort): SearchSnapshot {
  const query = rawQuery.trim()
  if (query === '') {
    throw new ApiError(400, msgEmptyQuery)
  }
  if (!['relevance', 'age', 'size', 'grabs'].includes(sort)) {
    throw new ApiError(400, 'sort must be relevance, age, size or grabs.')
  }
  const enabled = ctx.state.indexers.filter((i) => i.enabled)
  if (enabled.length === 0) {
    throw new ApiError(409, msgNoIndexer)
  }
  // A repeat of the same query and sort answers from the cache
  // (docs/api.md, Search: "the daemon should answer repeats from its
  // result cache").
  const recent = ctx.state.recent.filter((r) => r.query !== query)
  ctx.state.recent = [{ query, at: new Date().toISOString() }, ...recent].slice(0, 10)
  for (const existing of ctx.state.searches.values()) {
    if (existing.query === query && existing.sort === sort) {
      return snapshotOf(ctx, existing)
    }
  }
  const parsed = parseQuery(query, {
    indexers: enabled,
    categories: ctx.state.categories.map((c) => c.name),
  })
  const asked = enabled.filter(
    (i) =>
      (parsed.indexers.length === 0 || parsed.indexers.includes(i.id)) &&
      !parsed.excludedIndexers.includes(i.id),
  )
  const run: SearchRun = {
    id: newId(ctx.state, 's'),
    query,
    sort,
    problems: parsed.problems,
    results: generateResults(createRng(hashString(query.toLowerCase())), parsed, asked, query),
    filters: parsed.filters,
    indexers: new Map(),
    revision: 0,
    lastKey: '',
  }
  ctx.state.searches.set(run.id, run)
  for (const indexer of asked) {
    runIndexer(ctx, run, indexer)
  }
  return snapshotOf(ctx, run)
}

export function getRun(ctx: MockContext, id: string): SearchRun {
  const run = ctx.state.searches.get(id)
  // ?mock=search-expired: the daemon dropped every search right after it
  // started (docs/api.md, Search: kept 15 minutes after the last use).
  if (!run || ctx.state.scenario === 'search-expired') {
    throw new ApiError(404, msgSearchExpired)
  }
  return run
}

export function retryIndexer(
  ctx: MockContext,
  searchId: string,
  indexerId: string,
): SearchSnapshot {
  const run = getRun(ctx, searchId)
  const indexer = ctx.state.indexers.find((i) => i.id === indexerId)
  const current = run.indexers.get(indexerId)
  // internal/search service.go Retry: an indexer that is not part of the
  // run, or was deleted since, is ErrNotFound (404 like an expired search);
  // one that is still searching is left alone.
  if (!indexer || !current) {
    throw new ApiError(404, msgSearchExpired)
  }
  if (current.state !== 'searching') {
    runIndexer(ctx, run, indexer)
  }
  return snapshotOf(ctx, run)
}
