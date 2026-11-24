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
} from '../types'
import { makeJob } from './queueFixtures'
import { renumber } from './simulation'
import { snapshotOf } from './searchRuns'
import { newId, type MockContext } from './state'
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

export function updateJob(
  ctx: MockContext,
  id: string,
  patch: { paused?: boolean; position?: number; category?: string },
): Job {
  const { jobs } = ctx.state
  const job = findJob(ctx, id)
  if (
    patch.paused !== undefined &&
    (job.state === 'queued' || job.state === 'paused' || job.state === 'downloading')
  ) {
    job.state = patch.paused ? 'paused' : 'queued'
    if (patch.paused) {
      job.speed = 0
      job.etaSeconds = null
    }
  }
  if (patch.category !== undefined) {
    job.category = patch.category
  }
  if (patch.position !== undefined) {
    const ordered = [...jobs].sort((a, b) => a.position - b.position).filter((j) => j.id !== id)
    ordered.splice(Math.max(0, Math.min(patch.position, ordered.length)), 0, job)
    ordered.forEach((j, i) => {
      j.position = i
    })
  }
  for (const j of jobs) {
    ctx.emit({ type: 'job.updated', data: { ...j } })
  }
  emitStatus(ctx)
  return { ...job }
}

export function deleteJob(ctx: MockContext, id: string): void {
  findJob(ctx, id)
  ctx.state.jobs = ctx.state.jobs.filter((j) => j.id !== id)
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

type RetryStage = 'download' | 'repair' | 'extract'

export function addNzb(ctx: MockContext, req: AddNzbRequest): AddNzbResult {
  const category = req.category ?? 'Default'
  const state = req.paused ? 'paused' : 'queued'
  if (req.files && req.files.length > 0) {
    return {
      items: req.files.map((file) => {
        if (!/\.nzb$/i.test(file.name) || /bad/i.test(file.name)) {
          return { name: file.name, jobId: null, error: 'This is not a valid NZB file.' }
        }
        const name = file.name.replace(/\.nzb$/i, '')
        const job = enqueue(ctx, name, category, Math.max(file.size, 800 * 1024 * 1024), {
          state,
          source: 'upload',
        })
        return { name: file.name, jobId: job.id, error: null }
      }),
    }
  }
  const url = req.url ?? ''
  // The query string often carries the indexer's API key, so it never
  // becomes part of a job name or an echoed error.
  const path = url.split(/[?#]/)[0] ?? ''
  const last =
    path
      .split('/')
      .filter((p) => p !== '')
      .pop() ?? ''
  if (!/^https?:\/\//i.test(url) || /bad/i.test(url)) {
    return {
      items: [
        {
          name: path,
          jobId: null,
          error:
            'The link returned a web page, not an NZB. Check that it includes your indexer key.',
        },
      ],
    }
  }
  const name = last.replace(/\.nzb$/i, '') || 'Linked.Release.1080p.WEB-DL-GRP'
  const job = enqueue(ctx, name, category, 2_400_000_000, { state, source: 'url' })
  return { items: [{ name, jobId: job.id, error: null }] }
}

export function grab(ctx: MockContext, req: GrabRequest): Job {
  const { state } = ctx
  for (const run of state.searches.values()) {
    const result = run.results.find((r) => r.id === req.resultId)
    if (!result) {
      continue
    }
    state.grabbed.add(result.id)
    const job = enqueue(
      ctx,
      result.title,
      req.category ?? result.suggestedCategory,
      result.sizeBytes,
      {
        state: req.paused ? 'paused' : 'queued',
        source: 'search',
      },
    )
    for (const other of state.searches.values()) {
      if (other.results.some((r) => r.id === result.id)) {
        ctx.emit({ type: 'search.snapshot', data: snapshotOf(ctx, other) })
      }
    }
    return { ...job }
  }
  throw new ApiError(404, 'This result is no longer available. Search again.')
}

export function queryHistory(ctx: MockContext, q: HistoryQuery): HistoryPage {
  const text = q.text?.toLowerCase()
  const base = ctx.state.history.filter(
    (h) =>
      (q.category === undefined || h.category === q.category) &&
      (!text || h.name.toLowerCase().includes(text)),
  )
  const matching = q.status ? base.filter((h) => h.status === q.status) : base
  const offset = q.cursor ? Number(q.cursor) : 0
  const limit = q.limit ?? 30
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

/** The first stage each retry step needs the job to have reached. */
const retryNeeds: Record<RetryStage, JobState[]> = {
  download: [],
  repair: ['verifying', 'repairing', 'extracting', 'cleaning'],
  extract: ['extracting', 'cleaning'],
}

function canRetryFrom(failedStage: JobState | null, stage: RetryStage): boolean {
  const needs = retryNeeds[stage]
  return needs.length === 0 || (failedStage !== null && needs.includes(failedStage))
}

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
  if (item.status !== 'failed' || !canRetryFrom(item.failedStage, stage)) {
    throw new ApiError(409, retryConflictMessage)
  }
  state.history = state.history.filter((h) => h.id !== historyId)
  state.failureOutput.delete(historyId)
  const fromDownload = stage === 'download'
  return {
    ...enqueue(ctx, item.name, item.category, item.sizeBytes, {
      id: historyId,
      source: 'search',
      state: retryState[stage],
      doneBytes: fromDownload ? 0 : item.sizeBytes,
      stageProgress: fromDownload ? null : 0,
    }),
  }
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
}
