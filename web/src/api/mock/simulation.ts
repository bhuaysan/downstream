// Live simulation: one interval that moves the queue forward every second.

import type { HistoryItem, Job, JobState } from '../types'
import { createRng, MB, type Rng } from './rng'
import type { MockContext, MockState } from './state'
import { emitStatus } from './status'

const postStates: readonly JobState[] = ['verifying', 'repairing', 'extracting', 'cleaning']
const stageStep: Partial<Record<JobState, number>> = {
  verifying: 0.15,
  repairing: 0.08,
  extracting: 0.07,
  cleaning: 0.5,
}

/** Moves a job into a stage and remembers when, for the job detail's stage times. */
export function enterStage(state: MockState, job: Job, stage: JobState): void {
  job.state = stage
  const starts = state.stageStarts.get(job.id) ?? {}
  starts[stage] = new Date().toISOString()
  state.stageStarts.set(job.id, starts)
}

export function renumber(jobs: Job[]): void {
  jobs
    .sort((a, b) => a.position - b.position)
    .forEach((job, i) => {
      job.position = i
    })
}

function download(ctx: MockContext, rng: Rng): void {
  const { state } = ctx
  let job = state.jobs.find((j) => j.state === 'downloading')
  if (!job && !state.paused) {
    job = [...state.jobs].sort((a, b) => a.position - b.position).find((j) => j.state === 'queued')
    if (job) {
      enterStage(state, job, 'downloading')
      job.missingArticles = rng.chance(0.3) ? rng.int(20, 900) : 0
    }
  }
  const sample = (speed: number) => {
    state.speedHistory = [...state.speedHistory.slice(-59), Math.round(speed)]
  }
  if (!job || state.paused) {
    if (job) {
      job.speed = 0
      job.etaSeconds = null
      ctx.emit({ type: 'job.updated', data: { ...job } })
    }
    sample(0)
    return
  }
  const noisy = rng.float(34, 40) * MB
  const speed = Math.min(
    noisy,
    state.downloads.speedLimit ?? Infinity,
    job.sizeBytes - job.doneBytes,
  )
  job.doneBytes += speed
  job.speed = speed
  state.freeBytes = Math.max(0, state.freeBytes - speed)
  sample(speed)
  if (job.doneBytes >= job.sizeBytes) {
    enterStage(state, job, 'verifying')
    job.stageProgress = 0
    job.speed = 0
    job.etaSeconds = null
  } else {
    job.etaSeconds = Math.round((job.sizeBytes - job.doneBytes) / Math.max(speed, 1))
  }
  ctx.emit({ type: 'job.updated', data: { ...job } })
}

function finish(ctx: MockContext, job: Job): void {
  const { state } = ctx
  const folder = state.categories.find((c) => c.name === job.category)?.folder ?? job.category
  const item: HistoryItem = {
    id: job.id,
    name: job.name,
    category: job.category,
    status: 'completed',
    sizeBytes: job.sizeBytes,
    finishedAt: new Date().toISOString(),
    durationSeconds: Math.max(60, Math.round((Date.now() - Date.parse(job.addedAt)) / 1000)),
    outputPath: `${state.paths.completed.path}/${folder}/${job.name}`,
    failureReason: null,
    failedStage: null,
    retryStages: [],
  }
  state.jobs = state.jobs.filter((j) => j.id !== job.id)
  state.stageStarts.delete(job.id)
  renumber(state.jobs)
  state.history = [item, ...state.history]
  state.historySources.set(job.id, job.source)
  ctx.emit({ type: 'job.removed', data: { id: job.id } })
  ctx.emit({ type: 'history.added', data: item })
}

function postProcess(ctx: MockContext, job: Job): void {
  const progress = (job.stageProgress ?? 0) + (stageStep[job.state] ?? 0.1)
  if (progress < 1) {
    job.stageProgress = progress
    ctx.emit({ type: 'job.updated', data: { ...job } })
    return
  }
  const next: Partial<Record<JobState, JobState>> = {
    verifying: job.missingArticles > 0 ? 'repairing' : 'extracting',
    repairing: 'extracting',
    extracting: 'cleaning',
  }
  const following = next[job.state]
  if (!following) {
    finish(ctx, job)
    return
  }
  enterStage(ctx.state, job, following)
  job.stageProgress = 0
  ctx.emit({ type: 'job.updated', data: { ...job } })
}

/**
 * A resumed job that was paused after its download starts again at
 * verifying (docs/api.md, Queue). Post-processing does not wait for the
 * download slot or the global pause.
 */
function restartPostProcessing(ctx: MockContext): void {
  for (const job of ctx.state.jobs) {
    if (job.state === 'queued' && job.sizeBytes > 0 && job.doneBytes >= job.sizeBytes) {
      enterStage(ctx.state, job, 'verifying')
      job.stageProgress = 0
      ctx.emit({ type: 'job.updated', data: { ...job } })
    }
  }
}

function tick(ctx: MockContext, rng: Rng): void {
  restartPostProcessing(ctx)
  download(ctx, rng)
  for (const job of [...ctx.state.jobs]) {
    if (postStates.includes(job.state)) {
      postProcess(ctx, job)
    }
  }
  emitStatus(ctx)
}

export interface Simulation {
  /** Starts the interval for the first subscriber; the result stops it for the last. */
  acquire(): () => void
}

export function createSimulation(ctx: MockContext): Simulation {
  const rng = createRng(Date.now())
  let subscribers = 0
  let timer: ReturnType<typeof setInterval> | undefined
  return {
    acquire() {
      subscribers += 1
      if (subscribers === 1) {
        timer = setInterval(() => {
          tick(ctx, rng)
        }, 1000)
      }
      let released = false
      return () => {
        if (released) {
          return
        }
        released = true
        subscribers -= 1
        if (subscribers === 0) {
          clearInterval(timer)
          timer = undefined
        }
      }
    },
  }
}
