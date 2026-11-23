import type { JobState } from '../../api/types'

export type RetryStage = 'download' | 'repair' | 'extract'

/** The stage a retry restarts from, given where the job failed. */
export function retryStageFor(failedStage: JobState | null | undefined): RetryStage {
  if (failedStage === 'repairing') {
    return 'repair'
  }
  if (failedStage === 'extracting') {
    return 'extract'
  }
  return 'download'
}

export const retryLabels: Record<RetryStage, string> = {
  download: 'Retry',
  repair: 'Retry repair',
  extract: 'Retry extract',
}
