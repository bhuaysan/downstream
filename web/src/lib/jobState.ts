import type { Job, JobState } from '../api/types'

export const stateLabels: Record<JobState, string> = {
  queued: 'Queued',
  downloading: 'Downloading',
  verifying: 'Verifying',
  repairing: 'Repairing',
  extracting: 'Extracting',
  cleaning: 'Cleaning up',
  completed: 'Completed',
  failed: 'Failed',
  paused: 'Paused',
}

export function isPostProcessing(state: JobState): boolean {
  return (
    state === 'verifying' || state === 'repairing' || state === 'extracting' || state === 'cleaning'
  )
}

/** Shape of the status dot for a job state; the label always sits next to it. */
export function dotFor(state: JobState): 'ok' | 'running' | 'waiting' | 'failed' | 'idle' {
  switch (state) {
    case 'completed':
      return 'ok'
    case 'paused':
      return 'waiting'
    case 'failed':
      return 'failed'
    case 'queued':
      return 'idle'
    default:
      return 'running'
  }
}

/**
 * Jobs that can be paused or resumed by the user (docs/api.md, Queue): every
 * state up to extracting. A cleaning job cannot be paused (409); a paused
 * post-processing job starts again at verifying when resumed.
 */
export function canTogglePause(job: Job): boolean {
  switch (job.state) {
    case 'queued':
    case 'downloading':
    case 'verifying':
    case 'repairing':
    case 'extracting':
    case 'paused':
      return true
    default:
      return false
  }
}

export function isFinished(state: JobState): boolean {
  return state === 'completed' || state === 'failed'
}

export function downloadFraction(job: Job): number {
  return job.sizeBytes === 0 ? 0 : job.doneBytes / job.sizeBytes
}

export function jobProgress(job: Job): {
  value: number | undefined
  tone: 'info' | 'muted'
} {
  if (isPostProcessing(job.state)) {
    return { value: job.stageProgress ?? undefined, tone: 'info' }
  }
  if (job.state === 'downloading') {
    return { value: downloadFraction(job), tone: 'info' }
  }
  return { value: downloadFraction(job), tone: 'muted' }
}

/** "1,204 articles missing (0.8%)", or null when nothing is missing. */
export function missingLabel(job: Job): string | null {
  if (job.missingArticles <= 0) {
    return null
  }
  const pct = job.totalArticles === 0 ? 0 : (job.missingArticles / job.totalArticles) * 100
  const noun = job.missingArticles === 1 ? 'article' : 'articles'
  return `${job.missingArticles.toLocaleString('en')} ${noun} missing (${pct.toFixed(1)}%)`
}

export function percent(value: number | undefined): string {
  return value === undefined ? '' : `${String(Math.round(Math.min(Math.max(value, 0), 1) * 100))}%`
}
