import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'

import type { Job, JobDetail, JobFile, Server, StageLogEntry } from '../../api/types'
import { Band } from '../../components/shell/Band'
import { State, StatusDot, type StateKind } from '../../components/ui/State'
import { breakName } from '../../lib/breakName'
import { cn } from '../../lib/cn'
import { formatBytes, formatDuration, formatSpeed } from '../../lib/format'
import { isPostProcessing, percent, stateLabels } from '../../lib/jobState'

function doneOf(job: Job): string {
  return `${formatBytes(job.doneBytes)} of ${formatBytes(job.sizeBytes)}`
}

/** Four facts under the route; which ones depends on where the job is. */
export function Facts({
  job,
  files,
  place,
  queuePaused,
}: {
  job: Job
  files: number
  place: string
  queuePaused: boolean
}) {
  let facts: [string, string][]
  if (job.state === 'queued') {
    facts = [
      ['Size', formatBytes(job.sizeBytes)],
      ['Files', files.toLocaleString('en')],
      ['Position', place.replace(/ in line$/, '').replace(/^next$/, 'Next')],
    ]
  } else if (isPostProcessing(job.state)) {
    facts = [
      ['Stage', stateLabels[job.state]],
      ['Progress', job.stageProgress === null ? 'Working' : percent(job.stageProgress)],
      ['Size', formatBytes(job.sizeBytes)],
    ]
  } else {
    const held = job.state === 'paused' || queuePaused
    facts = [
      ['Downloaded', doneOf(job)],
      ['Speed', held ? 'Paused' : formatSpeed(job.speed)],
      [
        'Left',
        !held && job.etaSeconds !== null
          ? formatDuration(job.etaSeconds)
          : formatBytes(Math.max(0, job.sizeBytes - job.doneBytes)),
      ],
    ]
  }
  facts.push(['Category', job.category])
  return (
    <dl className="grid grid-cols-4 gap-x-6 gap-y-3 border-y border-rise py-4 max-[759px]:grid-cols-2">
      {facts.map(([term, value]) => (
        <div key={term} className="min-w-0">
          <dt className="text-label font-medium text-mute">{term}</dt>
          <dd className="mt-0.5 text-body text-ink [overflow-wrap:anywhere]">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

function missingLine(job: Job): string {
  if (job.missingArticles > 0) {
    const n = job.missingArticles.toLocaleString('en')
    const noun = job.missingArticles === 1 ? 'article is' : 'articles are'
    return `${n} ${noun} missing on every server.${job.state === 'repairing' ? ' par2 is repairing them.' : ''}`
  }
  return job.state === 'downloading' || job.state === 'paused'
    ? 'No article is missing on every server so far.'
    : 'Nothing was missing.'
}

function parLine(files: JobFile[]): string {
  const recovery = files.filter((f) => f.kind === 'par2-recovery')
  if (recovery.length === 0) {
    return ''
  }
  const held = recovery.filter((f) => f.heldBack).length
  const fetched = recovery.length - held
  const volumes = (n: number) => `${String(n)} recovery ${n === 1 ? 'volume' : 'volumes'}`
  if (fetched === 0) {
    return `${volumes(held)} held back until a repair needs them.`
  }
  return `${String(fetched)} of ${volumes(recovery.length)} fetched for the repair, ${String(held)} held back.`
}

/** Articles per server with each one's share, then what was missing and the par2 volumes. */
export function ServersPart({
  detail,
  job,
  servers,
}: {
  detail: JobDetail
  job: Job
  servers: Server[] | undefined
}) {
  const used = detail.servers.filter((s) => s.articles > 0)
  if (used.length === 0) {
    return null
  }
  const total = used.reduce((sum, s) => sum + s.articles, 0)
  const first = servers && servers.length > 0 ? Math.min(...servers.map((s) => s.priority)) : 0
  return (
    <section aria-labelledby="job-servers" className="mt-5">
      <h3 id="job-servers" className="mb-2 text-body font-medium text-ink">
        Articles by server
      </h3>
      <ul>
        {used.map((s) => {
          const server = servers?.find((x) => x.id === s.serverId)
          const share = total === 0 ? 0 : s.articles / total
          return (
            <li
              key={s.serverId}
              className="grid min-h-10 grid-cols-[minmax(0,1fr)_160px_96px] items-center gap-x-4 border-t border-rise py-1.5 text-small max-[759px]:grid-cols-[minmax(0,1fr)_auto]"
            >
              <span className="min-w-0 text-body text-ink [overflow-wrap:anywhere]">
                {s.serverName}
                {server && (
                  <small className="block text-label text-mute">
                    {server.priority > first ? 'backup, ' : ''}priority {server.priority}
                  </small>
                )}
              </span>
              <span
                role="img"
                aria-label={`${percent(share)} of the articles`}
                className="block h-1.5 overflow-hidden rounded-part bg-hair max-[759px]:hidden"
              >
                <i className="block h-full bg-mid" style={{ width: `${String(share * 100)}%` }} />
              </span>
              <span className="text-right text-ink-2">{s.articles.toLocaleString('en')}</span>
            </li>
          )
        })}
      </ul>
      <p className="mt-2 text-small text-mute">
        {missingLine(job)} {parLine(detail.files)}
      </p>
    </section>
  )
}

/** A file's state word: held back, done, partly done or not started. */
function fileState(file: JobFile, job: Job, running: boolean): [StateKind, string] {
  if (file.heldBack) {
    return ['idle', 'Held back']
  }
  const done = file.sizeBytes > 0 && file.doneBytes >= file.sizeBytes
  if (done) {
    return [
      'ok',
      file.kind === 'par2'
        ? 'Index fetched'
        : file.kind === 'par2-recovery'
          ? 'Fetched for repair'
          : 'Downloaded',
    ]
  }
  if (file.doneBytes > 0) {
    const pct = percent(file.sizeBytes === 0 ? 1 : file.doneBytes / file.sizeBytes)
    if (running) {
      return ['running', `Downloading ${pct}`]
    }
    return job.state === 'paused' || job.state === 'downloading'
      ? ['paused', `Paused ${pct}`]
      : ['waiting', `${pct} downloaded`]
  }
  return ['idle', 'Queued']
}

/** One depth band per file (the per-segment strip is in ROADMAP Later). */
export function FilesPart({
  files,
  job,
  running,
}: {
  files: JobFile[]
  job: Job
  running: boolean
}) {
  return (
    <ul aria-label="Files">
      {files.map((f) => {
        const [kind, word] = fileState(f, job, running)
        const partial = f.doneBytes > 0 && f.doneBytes < f.sizeBytes && !f.heldBack
        return (
          <li
            key={f.name}
            className="grid min-h-[42px] grid-cols-[minmax(0,1fr)_minmax(120px,200px)_64px_148px] items-center gap-x-3.5 border-t border-rise py-1.5 text-small max-[759px]:grid-cols-[minmax(0,1fr)_auto] max-[759px]:gap-y-1.5 max-[759px]:py-2"
          >
            <span className="min-w-0 text-ink [overflow-wrap:anywhere]">{breakName(f.name)}</span>
            <Band
              value={f.sizeBytes === 0 ? 0 : f.doneBytes / f.sizeBytes}
              running={running && partial}
              label={`${f.name}, ${word}`}
              className="max-[759px]:order-3 max-[759px]:col-span-full"
            />
            <span className="text-right text-mute max-[759px]:hidden">
              {formatBytes(f.sizeBytes)}
            </span>
            <State state={kind} className="text-ink-2 max-[759px]:justify-self-end">
              {word}
            </State>
          </li>
        )
      })}
    </ul>
  )
}

const levelState: Record<StageLogEntry['level'], StateKind | null> = {
  info: null,
  warn: 'waiting',
  error: 'failed',
}

function timeOf(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false })
}

export function LogPart({ log }: { log: StageLogEntry[] }) {
  if (log.length === 0) {
    return <p className="border-t border-rise py-2 text-small text-mute">Nothing logged yet.</p>
  }
  return (
    <ol aria-label="Log" className="text-small">
      {log.map((l, i) => {
        const state = levelState[l.level]
        return (
          <li
            key={i}
            className="grid grid-cols-[56px_minmax(0,1fr)] gap-3 border-t border-rise py-2 text-ink-2"
          >
            <time dateTime={l.at} className="text-mute">
              {timeOf(l.at)}
            </time>
            <span className="min-w-0 [overflow-wrap:anywhere]">
              {state && (
                <>
                  <StatusDot state={state} className="mr-2 align-[1px]" />
                  <span className="sr-only">{l.level === 'warn' ? 'Warning: ' : 'Error: '}</span>
                </>
              )}
              {l.message}
            </span>
          </li>
        )
      })}
    </ol>
  )
}

interface Tab {
  id: string
  label: string
  panel: ReactNode
}

/** Files and Log as a segmented tab list: arrow keys move between the tabs. */
export function DetailTabs({ tabs }: { tabs: Tab[] }) {
  const [active, setActive] = useState(tabs[0]?.id ?? '')
  const base = useId()
  const refs = useRef(new Map<string, HTMLButtonElement>())
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const i = tabs.findIndex((t) => t.id === active)
    const delta = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
    if (delta === 0) {
      return
    }
    e.preventDefault()
    const next = tabs[(i + delta + tabs.length) % tabs.length]
    if (next) {
      setActive(next.id)
      refs.current.get(next.id)?.focus()
    }
  }
  return (
    <div className="mt-6">
      <div
        role="tablist"
        aria-label="Job detail"
        onKeyDown={onKey}
        className="mb-3 flex w-max gap-0.5 rounded-surface bg-deep p-[3px]"
      >
        {tabs.map((t) => (
          <button
            key={t.id}
            ref={(el) => {
              if (el) {
                refs.current.set(t.id, el)
              } else {
                refs.current.delete(t.id)
              }
            }}
            id={`${base}-${t.id}-tab`}
            role="tab"
            type="button"
            aria-selected={t.id === active}
            aria-controls={`${base}-${t.id}`}
            tabIndex={t.id === active ? 0 : -1}
            onClick={() => {
              setActive(t.id)
            }}
            className={cn(
              'h-7 rounded-control px-3.5 text-small text-mute transition-colors hover:text-ink pointer-coarse:h-10',
              t.id === active && 'bg-rise font-medium text-ink',
            )}
          >
            {t.label}
          </button>
        ))}
      </div>
      {tabs.map((t) => (
        <div
          key={t.id}
          id={`${base}-${t.id}`}
          role="tabpanel"
          aria-labelledby={`${base}-${t.id}-tab`}
          hidden={t.id !== active}
        >
          {t.panel}
        </div>
      ))}
    </div>
  )
}
