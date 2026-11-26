// Which retries the mock offers for a history item (docs/api.md, History,
// retryStages). The generated history has no damaged articles, so download
// is always offered for a failed job; ?mock=history-no-retry adds one that
// has no retry.

import type { HistoryItem, JobState, RetryStage } from '../types'

/** The first stage each retry step needs the job to have reached. */
const retryNeeds: Record<RetryStage, JobState[]> = {
  download: [],
  repair: ['verifying', 'repairing', 'extracting', 'cleaning'],
  extract: ['extracting', 'cleaning'],
}

const order: RetryStage[] = ['download', 'repair', 'extract']

export function retryStagesFor(
  status: HistoryItem['status'],
  failedStage: JobState | null,
): RetryStage[] {
  if (status !== 'failed') {
    return []
  }
  return order.filter((stage) => {
    const needs = retryNeeds[stage]
    return needs.length === 0 || (failedStage !== null && needs.includes(failedStage))
  })
}
