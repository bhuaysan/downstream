import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useCallback, useState, type JSX } from 'react'

import { ApiError } from '../api/client'
import { useCategories, useQueue, useStatus } from '../api/queries'
import type { Category, Job } from '../api/types'
import { useConnection } from '../api/useConnection'
import { DeleteJobsDialog } from '../components/DeleteJobsDialog'
import { currentJob, totals } from '../components/shell/jobView'
import { useJobActions } from '../components/useJobActions'
import { useQueuePause } from '../components/useQueuePause'
import { cn } from '../lib/cn'
import { formatBytes } from '../lib/format'
import { BulkBar } from './queue/BulkBar'
import { JobDetailPane } from './queue/JobDetailPane'
import { JobList } from './queue/JobList'
import {
  EnginePausedNotice,
  PausedNotice,
  QueueEmpty,
  QueueError,
  QueueSkeleton,
  WarningNotices,
} from './queue/QueueStates'
import { useNarrow } from './queue/narrow'
import { useRowHandlers } from './queue/useRowHandlers'
import { useStateFlash } from './queue/useStateFlash'

/** Stable while categories load, so memoised rows do not re-render. */
const noCategories: Category[] = []

/** The job id in /queue/<id>, or null on /queue. */
function jobIdFrom(pathname: string): string | null {
  const match = /^\/queue\/([^/]+)/.exec(pathname)
  return match?.[1] ? decodeURIComponent(match[1]) : null
}

// The Queue page of the D2 prototype (proto.js initQueue): the job list
// beside the detail column. Below 1100 px the two take turns: /queue shows
// the list, /queue/<id> the detail with a way back. On wide screens /queue
// shows the running job's detail.
export function QueuePage(): JSX.Element {
  const navigate = useNavigate()
  // Read from the pathname: the typed route API loops back through the router types.
  const openId = jobIdFrom(useRouterState({ select: (s) => s.location.pathname }))
  const queue = useQueue()
  const status = useStatus()
  const categories = useCategories()
  const pause = useQueuePause()
  const actions = useJobActions()
  const offline = useConnection() === 'offline'
  // Narrow screens mount the detail only while a job is open, so a hidden
  // detail never moves focus or scrolls the list.
  const narrow = useNarrow()

  const [focusedId, setFocusedId] = useState<string | null>(null)
  const [focusRequest, setFocusRequest] = useState<string | null>(null)
  const [checkedIds, setCheckedIds] = useState<ReadonlySet<string>>(new Set())
  const [menuFor, setMenuFor] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<Job[]>([])

  const jobs = queue.data?.jobs
  const flashing = useStateFlash(jobs)
  const paused = queue.data?.paused ?? false
  const checked = new Set((jobs ?? []).filter((j) => checkedIds.has(j.id)).map((j) => j.id))
  const selected = (jobs ?? []).filter((j) => checked.has(j.id))
  // Jobs that finished while the delete dialog was open are no longer asked about.
  const toDelete = deleting.filter((d) => jobs?.some((j) => j.id === d.id))
  const warnings = status.data?.warnings ?? []
  const stopped = (jobs ?? []).filter((j) => j.state === 'paused' && j.pausedReason !== null)
  const shownId = openId ?? currentJob(queue.data)?.id ?? jobs?.[0]?.id ?? null
  const resume = () => {
    pause.setPaused(false)
  }

  const handlers = useRowHandlers({
    jobs,
    actions,
    setFocusedId,
    requestFocus: setFocusRequest,
    toggleChecked: (id) => {
      setCheckedIds((s) => {
        const next = new Set(s)
        if (!next.delete(id)) {
          next.add(id)
        }
        return next
      })
    },
    open: (job) => {
      void navigate({ to: '/queue/$jobId', params: { jobId: job.id }, replace: openId !== null })
    },
    setDeleting,
  })
  const onFocused = useCallback(() => {
    setFocusRequest(null)
  }, [])

  const backToList = (id: string | null) => {
    // The router would scroll to the top after the row scrolled into view.
    void navigate({ to: '/queue', resetScroll: false })
    if (id !== null) {
      setFocusedId(id)
      setFocusRequest(id)
    }
  }

  const notices = (
    <div className="flex flex-col gap-2 [&:not(:empty)]:mb-3">
      <WarningNotices warnings={warnings} />
      {paused && <PausedNotice onResume={resume} disabled={offline} />}
      {stopped.map((job) => (
        <EnginePausedNotice
          key={job.id}
          job={job}
          disabled={offline}
          onResume={() => void actions.setPaused([job], false)}
        />
      ))}
    </div>
  )

  if (jobs?.length === 0) {
    return <QueueEmpty disabled={offline} notices={notices} />
  }

  const t = totals(jobs ?? [])
  return (
    <div className="grid flex-1 grid-cols-[minmax(0,600px)_minmax(0,1fr)] items-start max-[1099px]:grid-cols-1">
      <section
        aria-labelledby="queue-title"
        className={cn(
          'min-w-0 self-stretch border-r border-hair px-8 pt-6 pb-(--shell-bottom)',
          'max-[1099px]:border-r-0 max-[759px]:px-4 max-[759px]:pt-4',
          openId !== null && 'max-[1099px]:hidden',
        )}
      >
        <div className="mb-3 flex flex-wrap items-baseline gap-x-4 gap-y-1">
          <h1 id="queue-title" className="text-title text-ink">
            Queue
          </h1>
          {jobs && (
            <span className="text-small text-mute">
              {String(t.active)} active · {String(t.waiting)} waiting ·{' '}
              {formatBytes(status.data?.queueLeftBytes ?? 0)} left
            </span>
          )}
        </div>
        {notices}

        {jobs === undefined ? (
          queue.isError ? (
            <QueueError
              unreachable={queue.error instanceof ApiError && queue.error.status === 0}
              message={queue.error.message}
              onRetry={() => {
                void queue.refetch()
              }}
            />
          ) : (
            <QueueSkeleton />
          )
        ) : (
          <>
            {selected.length > 0 && (
              <BulkBar
                selected={selected}
                disabled={offline}
                onPause={() => void actions.setPaused(selected, true)}
                onResume={() => void actions.setPaused(selected, false)}
                onTop={() => void actions.moveToTop(selected)}
                onDelete={() => {
                  setDeleting(selected)
                }}
                onClear={() => {
                  setCheckedIds(new Set())
                }}
              />
            )}
            <JobList
              jobs={jobs}
              focusedId={focusedId}
              focusRequest={openId === null ? focusRequest : null}
              onFocused={onFocused}
              openId={shownId}
              openMark={openId !== null ? 'always' : 'wide'}
              checked={checked}
              flashing={flashing}
              disabled={offline}
              queuePaused={paused}
              replace={openId !== null}
              categories={categories.data ?? noCategories}
              handlers={handlers}
              menuFor={menuFor}
              onMenu={setMenuFor}
            />
          </>
        )}
      </section>

      <div
        className={cn(
          'min-w-0 px-8 pt-6 pb-(--shell-bottom) max-[759px]:px-4 max-[759px]:pt-4',
          // Beside a long list the detail stays in view and scrolls on its own.
          'min-[1100px]:sticky min-[1100px]:top-(--shell-top) min-[1100px]:max-h-[calc(100dvh-var(--shell-top))] min-[1100px]:overflow-y-auto min-[1100px]:overscroll-contain',
          openId === null && 'max-[1099px]:hidden',
        )}
      >
        {shownId !== null && jobs && (!narrow || openId !== null) && (
          // Keyed by the job: switching jobs fades the new detail in.
          <div key={shownId} className="enter-rise">
          <JobDetailPane
            jobId={shownId}
            queueJob={jobs.find((j) => j.id === shownId)}
            jobs={jobs}
            queuePaused={paused}
            disabled={offline}
            onBack={() => {
              backToList(openId)
            }}
            onDeleted={() => {
              const index = jobs.findIndex((j) => j.id === shownId)
              const rest = jobs.filter((j) => j.id !== shownId)
              const next = rest[index] ?? rest.at(-1)
              backToList(next?.id ?? null)
            }}
          />
          </div>
        )}
      </div>

      <DeleteJobsDialog
        jobs={offline ? [] : toDelete}
        onClose={() => {
          setDeleting([])
        }}
        onConfirm={(deleteFiles) => {
          const targets = toDelete
          setDeleting([])
          setCheckedIds(new Set())
          void actions.remove(targets, deleteFiles)
        }}
      />
    </div>
  )
}
