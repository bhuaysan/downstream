import type { Job, StageLogEntry, StageTiming } from '../../api/types'
import { cn } from '../../lib/cn'
import { formatDuration } from '../../lib/format'
import { downloadFraction, isFinished, percent, stateLabels } from '../../lib/jobState'
import { Section } from './Section'

const levelStyle: Record<StageLogEntry['level'], string> = {
  info: 'text-subtle',
  warn: 'text-warn',
  error: 'text-danger',
}

export function StagesSection({ job, stages }: { job: Job; stages: StageTiming[] }) {
  if (stages.length === 0) {
    return null
  }
  const longest = Math.max(1, ...stages.map((s) => s.durationSeconds ?? 0))
  return (
    <Section title="Stages">
      <ol className="flex flex-col gap-2">
        {stages.map((s, i) => {
          const current = s.durationSeconds === null && !isFinished(job.state)
          const failed = job.state === 'failed' && i === stages.length - 1
          const live = s.stage === 'downloading' ? downloadFraction(job) : job.stageProgress
          const width = current ? (live ?? 0) : (s.durationSeconds ?? 0) / longest
          return (
            <li
              key={s.stage}
              aria-current={current ? 'step' : undefined}
              className="grid grid-cols-[6rem_minmax(0,1fr)_4.5rem] items-center gap-3 text-xs"
            >
              <span className={current ? 'font-medium text-fg' : 'text-muted'}>
                {stateLabels[s.stage]}
              </span>
              <span aria-hidden="true" className="h-1.5 overflow-hidden rounded-full bg-raised">
                <span
                  className={cn(
                    'block h-full rounded-full',
                    failed ? 'bg-danger' : s.stage === 'downloading' ? 'bg-info' : 'bg-warn',
                  )}
                  style={{ width: `${String(Math.max(2, Math.round(width * 100)))}%` }}
                />
              </span>
              <span className="text-right font-mono text-muted">
                {failed
                  ? 'failed'
                  : s.durationSeconds !== null
                    ? formatDuration(s.durationSeconds)
                    : percent(live ?? undefined) || 'now'}
              </span>
            </li>
          )
        })}
      </ol>
    </Section>
  )
}

function timeOf(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour12: false })
}

export function LogSection({ log }: { log: StageLogEntry[] }) {
  return (
    <details className="group rounded-lg border border-line">
      <summary className="cursor-pointer px-3 py-2 text-sm text-muted hover:text-fg">
        Stage log ({log.length})
      </summary>
      {log.length === 0 ? (
        <p className="border-t border-line px-3 py-2 text-xs text-subtle">Nothing logged yet.</p>
      ) : (
        <ul className="max-h-64 overflow-y-auto border-t border-line px-3 py-2">
          {log.map((l, i) => (
            <li key={i} className="flex gap-3 py-0.5 text-xs">
              <span className="shrink-0 font-mono text-subtle">{timeOf(l.at)}</span>
              <span className={cn('w-10 shrink-0 font-mono', levelStyle[l.level])}>{l.level}</span>
              <span className="min-w-0 break-words">{l.message}</span>
            </li>
          ))}
        </ul>
      )}
    </details>
  )
}
