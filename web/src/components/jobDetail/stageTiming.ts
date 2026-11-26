import type { Job, JobState, StageTiming } from '../../api/types'
import { downloadFraction, isFinished } from '../../lib/jobState'

/**
 * The stages that did work. The daemon ends a finished job with a terminal
 * `completed` or `failed` entry of 0 s; it is an outcome, not a stage.
 */
export function workStages(stages: StageTiming[]): StageTiming[] {
  return stages.filter((s) => s.stage !== 'completed' && s.stage !== 'failed')
}

/**
 * The stage that is running now: the one without a duration on a job that
 * has not finished. A finished stage always has a duration, 0 s included.
 */
export function runningStage(job: Job, stages: StageTiming[]): StageTiming | undefined {
  if (isFinished(job.state)) {
    return undefined
  }
  return stages.filter((s) => s.durationSeconds === null).at(-1)
}

/** Seconds since the stage started; never negative when the clocks disagree. */
export function elapsedSeconds(stage: StageTiming, now: number): number {
  return Math.max(0, (now - Date.parse(stage.startedAt)) / 1000)
}

/**
 * Live progress (0 to 1) of a running stage, or undefined when it is not
 * known: a stage without a progress report, or a stage the job has already
 * left while its detail is being fetched again.
 */
export function liveProgress(job: Job, stage: StageTiming): number | undefined {
  if (stage.stage !== job.state) {
    return undefined
  }
  if (stage.stage === 'downloading') {
    return downloadFraction(job)
  }
  return job.stageProgress ?? undefined
}

/** A job in the queue that is not working right now. */
export function isIdle(state: JobState): boolean {
  return state === 'paused' || state === 'queued'
}
