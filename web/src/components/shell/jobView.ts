import type { Job, QueueSnapshot } from '../../api/types'
import { formatBytes, formatDuration, formatSpeed } from '../../lib/format'
import { isPostProcessing, percent, stateLabels } from '../../lib/jobState'
import type { StateKind } from '../ui/State'

// What the run bar and the queue sheet say about jobs. Words and lines
// follow the D2 prototype (proto.js: jobState, jobLine, renderRunbar), with
// post-processing as a percentage of the stage (ROADMAP D2, Phase A).

export function isActive(job: Job): boolean {
  return job.state === 'downloading' || isPostProcessing(job.state)
}

/** Running now: an active job whose download is not held by the global pause. */
export function isRunning(job: Job, queuePaused: boolean): boolean {
  return isActive(job) && !(job.state === 'downloading' && queuePaused)
}

export interface Totals {
  active: number
  waiting: number
}

/** "1/3 active": active jobs out of every job still to finish. */
export function activeSummary(t: Totals): string {
  return `${String(t.active)}/${String(t.active + t.waiting)} active`
}

export function totals(jobs: readonly Job[]): Totals {
  return {
    active: jobs.filter(isActive).length,
    waiting: jobs.filter((j) => j.state === 'queued' || j.state === 'paused').length,
  }
}

/** The job the run bar shows: the downloading one, else the first active one. */
export function currentJob(queue: QueueSnapshot | undefined): Job | undefined {
  const jobs = queue?.jobs ?? []
  return jobs.find((j) => j.state === 'downloading') ?? jobs.find(isActive)
}

/** Progress of the band: the download, or the current post-processing stage. */
export function bandValue(job: Job): number {
  if (isPostProcessing(job.state)) {
    return job.stageProgress ?? 0
  }
  return job.sizeBytes === 0 ? 0 : job.doneBytes / job.sizeBytes
}

export function jobStateWord(job: Job, queuePaused: boolean): [StateKind, string] {
  if (job.state === 'downloading') {
    return queuePaused ? ['waiting', 'Waiting'] : ['running', 'Downloading']
  }
  if (isPostProcessing(job.state)) {
    return ['running', stateLabels[job.state]]
  }
  if (job.state === 'paused') {
    return ['paused', 'Paused']
  }
  return ['idle', stateLabels[job.state]]
}

/** 2nd, 3rd, 11th, 21st. */
function ordinal(n: number): string {
  const teen = n % 100 >= 11 && n % 100 <= 13
  return `${String(n)}${teen ? 'th' : (['th', 'st', 'nd', 'rd'][n % 10] ?? 'th')}`
}

function doneOfSize(job: Job): string {
  return `${formatBytes(job.doneBytes)} of ${formatBytes(job.sizeBytes)}`
}

/** "64% · 4.1 GB of 6.4 GB · 42.6 MB/s · 4 min left", one line under a job. */
export function jobLine(job: Job, jobs: readonly Job[], queuePaused: boolean): string {
  const pct = percent(bandValue(job))
  switch (job.state) {
    case 'downloading': {
      if (queuePaused) {
        return `${pct} · ${doneOfSize(job)} · resumes with the queue`
      }
      const eta = job.etaSeconds === null ? null : `${formatDuration(job.etaSeconds)} left`
      return [pct, doneOfSize(job), formatSpeed(job.speed), eta].filter(Boolean).join(' · ')
    }
    case 'paused':
      return `${pct} · ${doneOfSize(job)}${job.pausedReason ? ' · paused by Downstream' : ''}`
    case 'queued': {
      const ahead = jobs.filter((j) => j.state === 'queued' && j.position < job.position).length
      return `${formatBytes(job.sizeBytes)} · ${ahead === 0 ? 'next in line' : `${ordinal(ahead + 1)} in line`}`
    }
    default:
      return `${pct} · ${formatBytes(job.sizeBytes)}`
  }
}

/** The run bar's second line under the state word for the current job. */
export function runLine(job: Job): string {
  const pct = percent(bandValue(job))
  if (job.state === 'downloading' && job.etaSeconds !== null) {
    return `${pct} · ${formatDuration(job.etaSeconds)} left`
  }
  return pct
}
