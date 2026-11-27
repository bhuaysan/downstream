import type { Job, JobState, StageTiming } from '../../api/types'
import { cn } from '../../lib/cn'
import { formatDuration } from '../../lib/format'
import { stateLabels } from '../../lib/jobState'

/** The seven steps of the route, in pipeline order (CLAUDE.md, Job states). */
const steps: readonly JobState[] = [
  'queued',
  'downloading',
  'verifying',
  'repairing',
  'extracting',
  'cleaning',
  'completed',
]

// The route has no room for "Cleaning up".
const wordOf = (stage: JobState) => (stage === 'cleaning' ? 'Cleaning' : stateLabels[stage])

interface Props {
  job: Job
  stages: StageTiming[]
  /** Under the current step, for example "64% · 4 min left" or "next in line". */
  note?: string
  /** The current step is running now: its fill is frost. */
  running?: boolean
}

type Kind = 'past' | 'now' | 'failed' | 'next'

interface Step {
  stage: JobState
  kind: Kind
  /** Below the word: how long a past step took, "skipped", the note or "failed". */
  sub: string
}

/** The stage a job in the queue is at; a paused job is at the stage it left open. */
function currentStage(job: Job, stages: StageTiming[]): JobState {
  if (job.state !== 'paused') {
    return job.state
  }
  const open = stages.filter((s) => s.durationSeconds === null).at(-1)
  if (open) {
    return open.stage
  }
  return job.doneBytes > 0 ? 'downloading' : 'queued'
}

/** Seconds spent in a stage over all its runs (the par2 loop repeats stages). */
function took(stage: JobState, job: Job, stages: StageTiming[]): string {
  if (stage === 'queued') {
    const first = stages[0]
    if (!first) {
      return ''
    }
    return formatDuration(
      Math.max(0, (Date.parse(first.startedAt) - Date.parse(job.addedAt)) / 1000),
    )
  }
  const runs = stages.filter((s) => s.stage === stage)
  if (runs.length === 0) {
    return 'skipped'
  }
  return formatDuration(runs.reduce((sum, s) => sum + (s.durationSeconds ?? 0), 0))
}

function routeSteps(job: Job, stages: StageTiming[], note: string): Step[] {
  if (job.state === 'completed') {
    return steps.map((stage) => ({
      stage,
      kind: 'past',
      sub: stage === 'completed' ? '' : took(stage, job, stages),
    }))
  }
  const work = stages.filter((s) => s.stage !== 'completed' && s.stage !== 'failed')
  const at =
    job.state === 'failed' ? (work.at(-1)?.stage ?? 'downloading') : currentStage(job, stages)
  const index = steps.indexOf(at)
  return steps.map((stage, i) => {
    if (i < index) {
      return { stage, kind: 'past', sub: took(stage, job, stages) }
    }
    if (i === index) {
      return job.state === 'failed'
        ? { stage, kind: 'failed', sub: 'failed' }
        : { stage, kind: 'now', sub: note }
    }
    return { stage, kind: 'next', sub: '' }
  })
}

/** Progress of the current step, 0 to 1. */
function fillOf(job: Job, stage: JobState): number {
  if (stage === 'queued') {
    return 0
  }
  if (stage === 'downloading') {
    return job.sizeBytes === 0 ? 0 : job.doneBytes / job.sizeBytes
  }
  return job.state === stage ? (job.stageProgress ?? 0) : 0
}

const bars: Record<Kind, string> = {
  past: 'bg-far',
  now: 'bg-hair',
  failed: 'bg-fail',
  next: 'bg-hair',
}

/**
 * The stage route of the D2 prototype (proto.js routeHTML): seven steps
 * side by side, past steps in the far depth tint with how long they took,
 * the current step filled to its progress (frost while running), a failed
 * step in the failed colour. Works for queued, running, paused, completed
 * and failed jobs, so the Queue detail and History share it.
 */
export function StageRoute({ job, stages, note = '', running = false }: Props) {
  const list = routeSteps(job, stages, note)
  const current = list.find((s) => s.kind === 'now' || s.kind === 'failed')
  return (
    <div>
      <ol aria-label="Stages" className="grid grid-cols-7 gap-[3px] max-[759px]:gap-0.5">
        {list.map((s, i) => {
          const fill = s.kind === 'now' ? fillOf(job, s.stage) : 0
          const shown = s === current
          return (
            <li
              key={s.stage}
              aria-current={shown ? 'step' : undefined}
              className={cn(
                'min-w-0 text-label leading-[1.35]',
                shown ? 'font-medium text-ink' : 'text-mute',
              )}
            >
              <span
                aria-hidden="true"
                className={cn(
                  'relative mb-2 block h-3 overflow-hidden max-[759px]:mb-0',
                  bars[s.kind],
                  i === 0 && 'rounded-l-part',
                  i === list.length - 1 && 'rounded-r-part',
                )}
              >
                {s.kind === 'now' && (
                  <i
                    className={cn(
                      'absolute inset-y-0 left-0 block transition-[width] duration-(--motion-slow)',
                      running ? 'bg-frost' : 'bg-mid',
                    )}
                    style={{ width: `${String(Math.min(Math.max(fill, 0), 1) * 100)}%` }}
                  />
                )}
              </span>
              {/* Seven columns do not fit words on the phone: the line below the route says it. */}
              <span className="block max-[759px]:sr-only">
                {wordOf(s.stage)}
                {s.sub && (
                  <span className="block font-normal text-mute">
                    {s.kind === 'past' && s.sub !== 'skipped' && (
                      <span className="sr-only">took </span>
                    )}
                    {s.sub}
                  </span>
                )}
              </span>
            </li>
          )
        })}
      </ol>
      {current && (
        <p aria-hidden="true" className="mt-2 text-label text-mute min-[760px]:hidden">
          <span className="font-medium text-ink">{wordOf(current.stage)}</span>
          {current.sub && ` · ${current.sub}`}
        </p>
      )}
    </div>
  )
}
