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

export function percent(value: number | undefined): string {
  return value === undefined ? '' : `${String(Math.round(Math.min(Math.max(value, 0), 1) * 100))}%`
}
