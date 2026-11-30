// Queue, history and grab operations on the in-memory state.

import { ApiError } from '../client'
import type {
  AddNzbRequest,
  AddNzbResult,
  GrabRequest,
  HistoryPage,
  HistoryQuery,
  Job,
  JobState,
  RetryStage,
} from '../types'
import { makeJob } from './queueFixtures'
import { enterStage, renumber } from './simulation'
import { msgSearchExpired, snapshotOf } from './searchRuns'
import { resolveCategory } from './settingsOps'
import { emitJobs, newId, type MockContext } from './state'
import { emitStatus } from './status'

function findJob(ctx: MockContext, id: string): Job {
  const job = ctx.state.jobs.find((j) => j.id === id)
  if (!job) {
    throw new ApiError(404, 'This job is no longer in the queue.')
  }
  return job
}

export function setQueuePaused(ctx: MockContext, paused: boolean): void {
  ctx.state.paused = paused
  ctx.emit({ type: 'queue.paused', data: { paused } })
  emitStatus(ctx)
}

// Go answers both "finished meanwhile" and "cannot pause while cleaning"
// with engine.ErrInvalidState (internal/api/errors.go, internal/engine
// commands.go setJobPausedLocked).
const msgNotInQueue = 'The job is no longer in the queue.'

/** States a job can be paused in (internal/engine commands.go). */
const pausable: readonly JobState[] = [
  'queued',
  'downloading',
  'verifying',
  'repairing',
  'extracting',
]

function setJobPaused(job: Job, paused: boolean): void {
  if (paused) {
    if (job.state === 'paused') {
      return
    }
    if (!pausable.includes(job.state)) {
      throw new ApiError(409, msgNotInQueue)
    }
    job.state = 'paused'
    job.speed = 0
    job.etaSeconds = null
    // A paused post-processing job starts again at verifying.
    job.stageProgress = null
    return
  }
  if (job.state === 'paused') {
    // Resuming clears the engine's own pause reason (docs/api.md, Queue).
    job.state = 'queued'
    job.pausedReason = null
  }
}

/** internal/api/queue.go patchJob: category first, then paused, then position. */
export function updateJob(
  ctx: MockContext,
  id: string,
  patch: { paused?: boolean; position?: number; category?: string },
): Job {
  const { jobs } = ctx.state
  if (patch.paused === undefined && patch.position === undefined && patch.category === undefined) {
    throw new ApiError(400, 'Nothing to change: send paused, category or position.')
  }
  const category = patch.category === undefined ? undefined : resolveCategory(ctx, patch.category)
  const job = findJob(ctx, id)
  const changed = new Set<Job>()
  if (patch.paused !== undefined) {
    setJobPaused(job, patch.paused)
    changed.add(job)
  }
  if (category !== undefined) {
    job.category = category
    changed.add(job)
  }
  if (patch.position !== undefined) {
    const ordered = [...jobs].sort((a, b) => a.position - b.position).filter((j) => j.id !== id)
    ordered.splice(Math.max(0, Math.min(patch.position, ordered.length)), 0, job)
    ordered.forEach((j, i) => {
      if (j.position !== i) {
        j.position = i
        changed.add(j)
      }
    })
  }
  emitJobs(ctx, [...changed])
  emitStatus(ctx)
  return { ...job }
}

export function deleteJob(ctx: MockContext, id: string): void {
  findJob(ctx, id)
  ctx.state.jobs = ctx.state.jobs.filter((j) => j.id !== id)
  ctx.state.stageStarts.delete(id)
  renumber(ctx.state.jobs)
  ctx.emit({ type: 'job.removed', data: { id } })
  emitStatus(ctx)
}

function enqueue(
  ctx: MockContext,
  name: string,
  category: string,
  sizeBytes: number,
  over: Partial<Job>,
): Job {
  const { state } = ctx
  const job = makeJob(over.id ?? newId(state, 'job'), {
    name,
    category,
    sizeBytes,
    position: state.jobs.length,
    ...over,
  })
  state.jobs.push(job)
  ctx.emit({ type: 'job.updated', data: { ...job } })
  emitStatus(ctx)
  return job
}

/**
 * internal/api/nzb.go nzbName: the last path element without .nzb or
 * .nzb.gz and without control or invisible formatting characters.
 */
export function nzbName(name: string): string {
  const base = name.replace(/\\/g, '/').split('/').pop() ?? ''
  const trimmed = base.replace(/\.nzb(\.gz)?$/i, '')
  if (trimmed === '.' || trimmed === '..') {
    return ''
  }
  return trimmed.replace(/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/gu, '').trim()
}

/** internal/api/nzb.go urlName: the last path element, or the host. */
function urlName(url: URL): string {
  const last = url.pathname
    .split('/')
    .filter((p) => p !== '')
    .pop()
  if (last === undefined) {
    return url.hostname
  }
  try {
    return nzbName(decodeURIComponent(last))
  } catch {
    return nzbName(last)
  }
}

// The mock cannot read the upload synchronously, so the name decides what
// it accepts: .nzb or .nzb.gz files without "bad" in the name are valid.
// Item texts from internal/api/nzb.go.
export function addNzb(ctx: MockContext, req: AddNzbRequest): AddNzbResult {
  const state = req.paused ? 'paused' : 'queued'
  if (req.files !== undefined) {
    if (req.files.length === 0) {
      throw new ApiError(400, 'No NZB file in the upload.')
    }
    const category = resolveCategory(ctx, req.category)
    return {
      items: req.files.map((file) => {
        const name = nzbName(file.name) || file.name
        if (!/\.nzb(\.gz)?$/i.test(file.name) || /bad/i.test(file.name)) {
          return { name, jobId: null, error: 'This is not a valid NZB file.' }
        }
        if (file.size > 100 * 1024 * 1024) {
          return { name, jobId: null, error: 'The NZB file is too large.' }
        }
        const job = enqueue(ctx, name, category, Math.max(file.size, 800 * 1024 * 1024), {
          state,
          source: 'upload',
        })
        return { name: job.name, jobId: job.id, error: null }
      }),
    }
  }
  let url: URL
  try {
    url = new URL((req.url ?? '').trim())
  } catch {
    throw new ApiError(400, 'url must be an http or https link.')
  }
  if ((url.protocol !== 'http:' && url.protocol !== 'https:') || url.hostname === '') {
    throw new ApiError(400, 'url must be an http or https link.')
  }
  const category = resolveCategory(ctx, req.category)
  // The query string often carries the indexer's API key, so it never
  // becomes part of a job name or an echoed error.
  const name = urlName(url)
  if (/bad/i.test(url.href)) {
    return {
      items: [
        {
          name,
          jobId: null,
          error:
            'The link returned a web page, not an NZB. Check that it includes your indexer key.',
        },
      ],
    }
  }
  if (/missing|404/i.test(url.pathname)) {
    return {
      items: [{ name, jobId: null, error: 'The URL answered with HTTP 404 Not Found.' }],
    }
  }
  const job = enqueue(ctx, name || 'Linked.Release.1080p.WEB-DL-GRP', category, 2_400_000_000, {
    state,
    source: 'url',
  })
  return { items: [{ name: job.name, jobId: job.id, error: null }] }
}

/** internal/api/search.go grab: category check, then the result, then the suggested category. */
export function grab(ctx: MockContext, req: GrabRequest): Job {
  const { state } = ctx
  if (req.resultId === '') {
    throw new ApiError(400, 'resultId must not be empty.')
  }
  if (req.category !== undefined && req.category !== '') {
    resolveCategory(ctx, req.category)
  }
  // internal/api/search.go grab: Search.Grab answers ErrNotRunning (503)
  // or ErrNotFound (404) before any NZB is fetched.
  if (state.scenario === 'grab-503') {
    throw new ApiError(503, 'Downstream is starting or stopping. Try again in a moment.')
  }
  if (state.scenario === 'search-expired') {
    throw new ApiError(404, msgSearchExpired)
  }
  for (const run of state.searches.values()) {
    const result = run.results.find((r) => r.id === req.resultId)
    if (!result) {
      continue
    }
    if (state.scenario === 'grab-502') {
      // Every source failed; the text is the last source's message
      // (internal/search/errors.go Message for indexer.ErrNoSuchItem).
      const last = result.sources.at(-1)?.indexerName ?? 'The indexer'
      throw new ApiError(502, `${last} no longer has this release.`)
    }
    const category = resolveCategory(ctx, req.category || result.suggestedCategory)
    state.grabbed.add(result.id)
    const job = enqueue(ctx, result.title, category, result.sizeBytes, {
      state: req.paused ? 'paused' : 'queued',
      source: 'search',
    })
    for (const other of state.searches.values()) {
      if (other.results.some((r) => r.id === result.id)) {
        ctx.emit({ type: 'search.snapshot', data: snapshotOf(ctx, other) })
      }
    }
    return { ...job }
  }
  throw new ApiError(404, msgSearchExpired)
}

/**
 * internal/api/history.go listHistory with docs/api.md, History: limit
 * 1–200 (default 50), category ignoring case. The status is typed, so a
 * bad one cannot reach the mock.
 */
export function queryHistory(ctx: MockContext, q: HistoryQuery): HistoryPage {
  const limit = q.limit ?? 50
  if (!Number.isInteger(limit) || limit < 1 || limit > 200) {
    throw new ApiError(400, 'limit must be a whole number from 1 to 200.')
  }
  const offset = q.cursor ? Number(q.cursor) : 0
  if (!Number.isInteger(offset) || offset < 0) {
    throw new ApiError(400, 'The page cursor is not valid. Reload the list.')
  }
  const text = q.text?.toLowerCase()
  const category = q.category?.toLowerCase()
  const base = ctx.state.history.filter(
    (h) =>
      (!category || h.category.toLowerCase() === category) &&
      (!text || h.name.toLowerCase().includes(text)),
  )
  const matching = q.status ? base.filter((h) => h.status === q.status) : base
  const items = matching.slice(offset, offset + limit)
  return {
    items,
    nextCursor: offset + limit < matching.length ? String(offset + limit) : null,
    failedCount: base.filter((h) => h.status === 'failed').length,
  }
}

const retryState: Record<RetryStage, JobState> = {
  download: 'queued',
  repair: 'verifying',
  extract: 'extracting',
}

const retryConflictMessage =
  'This job cannot be retried from that step. Only failed jobs can be retried, and not from a later step than the one that failed.'

/** The job comes back under its own id, starting at the stage asked for. */
export function retryJob(ctx: MockContext, historyId: string, stage: RetryStage = 'download'): Job {
  const { state } = ctx
  const item = state.history.find((h) => h.id === historyId)
  if (!item && state.jobs.some((j) => j.id === historyId)) {
    throw new ApiError(409, retryConflictMessage)
  }
  if (!item) {
    throw new ApiError(404, 'This item is no longer in the history.')
  }
  if (!item.retryStages.includes(stage)) {
    throw new ApiError(409, retryConflictMessage)
  }
  state.history = state.history.filter((h) => h.id !== historyId)
  state.failureOutput.delete(historyId)
  const source = state.historySources.get(historyId)
  state.historySources.delete(historyId)
  const fromDownload = stage === 'download'
  const job = enqueue(ctx, item.name, item.category, item.sizeBytes, {
    id: historyId,
    // The job keeps how it was added (Go requeues the same job row).
    source: source ?? 'search',
    state: retryState[stage],
    doneBytes: fromDownload ? 0 : item.sizeBytes,
    stageProgress: fromDownload ? null : 0,
  })
  if (!fromDownload) {
    enterStage(state, job, job.state)
  }
  return { ...job }
}

export function deleteHistoryItem(ctx: MockContext, id: string): void {
  if (ctx.state.jobs.some((j) => j.id === id)) {
    throw new ApiError(409, 'The job is still in the queue. Remove it from the queue instead.')
  }
  if (!ctx.state.history.some((h) => h.id === id)) {
    throw new ApiError(404, 'This item is no longer in the history.')
  }
  ctx.state.history = ctx.state.history.filter((h) => h.id !== id)
  ctx.state.failureOutput.delete(id)
  ctx.state.historySources.delete(id)
}
