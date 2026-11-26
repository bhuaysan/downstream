import type { RetryStage } from '../../api/types'

export const retryLabels: Record<RetryStage, string> = {
  download: 'Retry download',
  repair: 'Retry repair',
  extract: 'Retry extract',
}

/**
 * The retry the UI leads with: the last listed stage, which restarts latest
 * and redoes the least work. Null when no retry can help.
 */
export function primaryRetry(stages: readonly RetryStage[]): RetryStage | null {
  return stages.at(-1) ?? null
}

/** Shown on a failed job the daemon offers no retry for. */
export const noRetryHint =
  'A retry would fail the same way, so none is offered. Grab the release again from search, or delete this entry.'
