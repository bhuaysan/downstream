// The life of a mock search: indexers answer one by one and each answer
// emits a search.snapshot event.

import { ApiError } from '../client'
import type { Indexer, SearchResult, SearchSnapshot, SearchSort } from '../types'
import { computeFacets } from './searchFacets'
import { ageDays, parseQuery } from './searchQuery'
import { generateResults } from './searchResults'
import { createRng, hashString } from './rng'
import { newId, type MockContext, type SearchRun } from './state'

const TIMEOUT_MS = 4000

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
  const visible: SearchResult[] = []
  for (const result of run.results) {
    const sources = result.sources.filter((s) => done.has(s.indexerId))
    if (sources.length > 0) {
      visible.push({ ...result, sources, inQueue: ctx.state.grabbed.has(result.id) })
    }
  }
  const results = sortResults(visible, run.sort)
  run.revision++
  return {
    id: run.id,
    query: run.query,
    sort: run.sort,
    revision: run.revision,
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
    facets: computeFacets(results),
    problems: run.problems,
  }
}

function runIndexer(ctx: MockContext, run: SearchRun, indexer: Indexer): void {
  run.indexers.set(indexer.id, { state: 'searching', error: null, durationMs: null })
  const timedOut = indexer.id === 'idx-brackwater'
  setTimeout(() => {
    run.indexers.set(
      indexer.id,
      timedOut
        ? { state: 'timeout', error: `${indexer.name} timed out after 15 s.`, durationMs: 15000 }
        : { state: 'done', error: null, durationMs: delayFor(indexer.id) },
    )
    ctx.emit({ type: 'search.snapshot', data: snapshotOf(ctx, run) })
  }, delayFor(indexer.id))
}

export function startRun(ctx: MockContext, query: string, sort: SearchSort): SearchSnapshot {
  const parsed = parseQuery(query)
  const enabled = ctx.state.indexers.filter((i) => i.enabled)
  const run: SearchRun = {
    id: newId(ctx.state, 's'),
    query,
    sort,
    problems: parsed.problems,
    results: generateResults(createRng(hashString(query.toLowerCase())), parsed, enabled, query),
    indexers: new Map(),
    revision: 0,
  }
  ctx.state.searches.set(run.id, run)
  const recent = ctx.state.recent.filter((r) => r.query !== query)
  ctx.state.recent = [{ query, at: new Date().toISOString() }, ...recent].slice(0, 10)
  for (const indexer of enabled) {
    runIndexer(ctx, run, indexer)
  }
  return snapshotOf(ctx, run)
}

export function getRun(ctx: MockContext, id: string): SearchRun {
  const run = ctx.state.searches.get(id)
  if (!run) {
    throw new ApiError(404, 'This search has expired. Run it again.')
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
  if (!indexer || !run.indexers.has(indexerId)) {
    throw new ApiError(404, 'This indexer was not part of the search.')
  }
  runIndexer(ctx, run, indexer)
  return snapshotOf(ctx, run)
}
