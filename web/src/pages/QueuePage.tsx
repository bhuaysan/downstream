import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useRef, useState, type JSX } from 'react'

import { ApiError } from '../api/client'
import { useCategories, useQueue, useStatus } from '../api/queries'
import type { Category, Job } from '../api/types'
import { useConnection } from '../api/useConnection'
import { useAddNzbDialog } from '../components/addNzbContext'
import { DeleteJobsDialog } from '../components/DeleteJobsDialog'
import { JobDetailDrawer } from '../components/JobDetailDrawer'
import { useJobActions } from '../components/useJobActions'
import { useQueuePause } from '../components/useQueuePause'
import { SPEED_WINDOW } from '../lib/sparkPath'
import { BulkBar, QueueHeader } from './queue/QueueHeader'
import { SpeedPanel } from './queue/SpeedPanel'
import { QueueTable } from './queue/QueueTable'
import {
  PausedBanner,
  QueueEmpty,
  QueueError,
  QueueSkeleton,
  WarningBanners,
} from './queue/QueueStates'
import { useRowHandlers } from './queue/useRowHandlers'
import { useStateFlash } from './queue/useStateFlash'

/** Stable while categories load, so memoised rows do not re-render. */
const noCategories: Category[] = []

/** The job id in /queue/<id>, or null on /queue. */
function jobIdFrom(pathname: string): string | null {
  const match = /^\/queue\/([^/]+)/.exec(pathname)
  return match?.[1] ? decodeURIComponent(match[1]) : null
}

export function QueuePage(): JSX.Element {
  const navigate = useNavigate()
  // Read from the pathname: the typed route API loops back through the router types.
  const openId = jobIdFrom(useRouterState({ select: (s) => s.location.pathname }))
  const queue = useQueue()
  const status = useStatus()
  const categories = useCategories()
  const pause = useQueuePause()
  const actions = useJobActions()
  const addNzb = useAddNzbDialog()
  const offline = useConnection() === 'offline'

  const [focusedId, setFocusedId] = useState<string | null>(null)
  const [checkedIds, setCheckedIds] = useState<ReadonlySet<string>>(new Set())
  const [menuFor, setMenuFor] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<Job[]>([])
  const listRef = useRef<HTMLDivElement>(null)

  const jobs = queue.data?.jobs
  const flashing = useStateFlash(jobs)
  const paused = queue.data?.paused ?? false
  const checked = new Set((jobs ?? []).filter((j) => checkedIds.has(j.id)).map((j) => j.id))
  const selected = (jobs ?? []).filter((j) => checked.has(j.id))
  const warnings = status.data?.warnings ?? []
  const diskFull = warnings.some((w) => w.kind === 'disk-full')
  const resume = () => {
    pause.setPaused(false)
  }

  const handlers = useRowHandlers({
    jobs,
    actions,
    setFocusedId,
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
      void navigate({ to: '/queue/$jobId', params: { jobId: job.id } })
    },
    setDeleting,
    // The table scrolls the focused row into view itself.
    focusList: () => {
      listRef.current?.focus({ preventScroll: true })
    },
  })
  const resumeJob = (id: string) => {
    const job = jobs?.find((j) => j.id === id)
    if (job) {
      void actions.setPaused([job], false)
    }
  }

  return (
    <div className="flex flex-col gap-4 px-4 py-5 md:px-6">
      <h1 className="sr-only">Queue</h1>
      <QueueHeader
        jobs={jobs}
        paused={paused}
        disabled={offline || !status.data}
        onTogglePaused={() => {
          pause.setPaused(!paused)
        }}
        onAdd={() => {
          addNzb.open()
        }}
      />
      <WarningBanners
        warnings={warnings}
        paused={paused}
        onResume={resume}
        jobIds={jobs?.map((j) => j.id)}
        onResumeJob={resumeJob}
        onShowJob={handlers.onFocus}
        disabled={offline}
      />
      {paused && !diskFull && <PausedBanner onResume={resume} disabled={offline} />}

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
      ) : jobs.length === 0 ? (
        <QueueEmpty disabled={offline} />
      ) : (
        <div className={offline ? 'flex flex-col gap-3 opacity-60' : 'flex flex-col gap-3'}>
          {status.data && (
            <SpeedPanel
              samples={status.data.speedHistory.slice(-SPEED_WINDOW)}
              speed={status.data.speed}
              limit={status.data.speedLimit}
              paused={paused}
            />
          )}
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
          <QueueTable
            jobs={jobs}
            queuePaused={paused}
            focusedId={focusedId}
            checked={checked}
            flashing={flashing}
            disabled={offline}
            categories={categories.data ?? noCategories}
            handlers={handlers}
            menuFor={menuFor}
            onMenu={setMenuFor}
            containerRef={listRef}
          />
        </div>
      )}

      <JobDetailDrawer
        jobId={openId}
        onClose={() => {
          void navigate({ to: '/queue' })
        }}
      />
      <DeleteJobsDialog
        jobs={offline ? [] : deleting}
        onClose={() => {
          setDeleting([])
        }}
        onConfirm={(deleteFiles) => {
          const targets = deleting
          setDeleting([])
          void actions.remove(targets, deleteFiles)
        }}
      />
    </div>
  )
}
