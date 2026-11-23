import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useRef, useState, type JSX } from 'react'

import { useSetQueuePaused } from '../api/mutations'
import { useCategories, useQueue, useStatus } from '../api/queries'
import type { Job } from '../api/types'
import { useConnection } from '../api/useConnection'
import { useAddNzbDialog } from '../components/addNzbContext'
import { DeleteJobsDialog } from '../components/DeleteJobsDialog'
import { JobDetailDrawer } from '../components/JobDetailDrawer'
import { useJobActions } from '../components/useJobActions'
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
import type { RowHandlers } from './queue/rowHandlers'
import { useStateFlash } from './queue/useStateFlash'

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
  const setQueuePaused = useSetQueuePaused()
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
    setQueuePaused.mutate(false)
  }

  const handlers: RowHandlers = {
    onFocus: (id) => {
      setFocusedId(id)
      listRef.current?.focus()
    },
    onCheck: (id) => {
      setCheckedIds((s) => {
        const next = new Set(s)
        if (!next.delete(id)) {
          next.add(id)
        }
        return next
      })
    },
    onOpen: (job) => {
      void navigate({ to: '/queue/$jobId', params: { jobId: job.id } })
    },
    onTogglePause: (job) => void actions.togglePause(job),
    onMove: (job, to) => void actions.move(job, to, jobs?.length ?? 0),
    onCategory: (job, category) => void actions.setCategory(job, category),
    onDelete: setDeleting,
  }

  return (
    <div className="flex flex-col gap-4 px-4 py-5 md:px-6">
      <h1 className="sr-only">Queue</h1>
      <QueueHeader
        jobs={jobs}
        paused={paused}
        disabled={offline || !status.data}
        onTogglePaused={() => {
          setQueuePaused.mutate(!paused)
        }}
        onAdd={() => {
          addNzb.open()
        }}
      />
      <WarningBanners warnings={warnings} paused={paused} onResume={resume} disabled={offline} />
      {paused && !diskFull && <PausedBanner onResume={resume} disabled={offline} />}

      {jobs === undefined ? (
        queue.isError ? (
          <QueueError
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
              samples={status.data.speedHistory}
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
            categories={categories.data ?? []}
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
