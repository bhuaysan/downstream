import { Link } from '@tanstack/react-router'
import { useEffect, useRef, useState, type RefObject } from 'react'

import { useJob, useServers } from '../../api/queries'
import type { Job, JobDetail } from '../../api/types'
import { isRunning, runLine } from '../../components/shell/jobView'
import { Button } from '../../components/ui/Button'
import { Checkbox } from '../../components/ui/Choice'
import { Notice } from '../../components/ui/Notice'
import { Skeleton } from '../../components/ui/Skeleton'
import { useJobActions } from '../../components/useJobActions'
import { breakName } from '../../lib/breakName'
import { formatBytes } from '../../lib/format'
import { canTogglePause, isFinished, isPostProcessing, percent } from '../../lib/jobState'
import { DetailTabs, Facts, FilesPart, LogPart, ServersPart } from './detailParts'
import { narrowQuery } from './narrow'
import { placeInLine } from './placeInLine'
import { StageRoute } from './StageRoute'

interface Props {
  jobId: string
  /** The job as the queue has it now; undefined once it left the queue. */
  queueJob: Job | undefined
  jobs: readonly Job[]
  queuePaused: boolean
  disabled: boolean
  /** Narrow screens: back to the list. */
  onBack: () => void
  onDeleted: () => void
}

const detailTitleId = 'job-detail-title'

const sourceLabels = {
  search: 'from Search',
  upload: 'uploaded',
  url: 'from a link',
  watch: 'from the watch folder',
} as const

// The detail column (proto.js jobDetail): heading and actions, the
// engine-paused notice, the stage route, four facts, articles by server,
// then Files and Log as tabs.
export function JobDetailPane(props: Props) {
  const { jobId, queueJob } = props
  const query = useJob(jobId)
  useLiveFiles(queueJob, query.refetch)

  return (
    <section aria-labelledby={detailTitleId} className="min-w-0">
      <Button
        size="sm"
        variant="outline"
        icon="back"
        onClick={props.onBack}
        className="mb-3 min-[1100px]:hidden"
      >
        Back to queue
      </Button>
      {query.data && (queueJob || isFinished(query.data.job.state)) ? (
        // Keyed by job: another job starts without a delete confirmation left
        // open, and its loaded detail fades in (the skeleton just appears).
        <div key={jobId} className="enter-rise">
          <DetailBody {...props} detail={query.data} job={queueJob ?? query.data.job} />
        </div>
      ) : query.isError || (query.data && !queueJob) ? (
        <Gone
          onRetry={query.isError ? () => void query.refetch() : undefined}
          message={query.error?.message}
        />
      ) : (
        <div aria-busy="true" aria-label="Loading the job" className="flex flex-col gap-4">
          <h2 id={detailTitleId} className="sr-only">
            Loading the job
          </h2>
          <Skeleton className="h-5 w-3/4" />
          <Skeleton className="h-3 w-full" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-40 w-full" />
        </div>
      )}
    </section>
  )
}

/**
 * Files, stages and the log only come with GET /api/jobs/{id}; job.updated
 * carries the job alone (docs/api.md, Events). While the open job
 * downloads, its file bands would stand still, so a job.updated that moved
 * the download fetches the detail again, at most every 5 s. No timer runs:
 * nothing is fetched while no event arrives.
 */
function useLiveFiles(job: Job | undefined, refetch: () => Promise<unknown>) {
  // When the detail was last fetched; null until the first event after mount,
  // which only starts the clock (the mount itself just fetched).
  const last = useRef<number | null>(null)
  const done = job?.doneBytes
  const downloading = job?.state === 'downloading'
  useEffect(() => {
    if (done === undefined || !downloading) {
      return
    }
    const now = Date.now()
    if (last.current === null) {
      last.current = now
      return
    }
    if (now - last.current < 5000) {
      return
    }
    last.current = now
    void refetch()
  }, [done, downloading, refetch])
}

function Gone({ onRetry, message }: { onRetry?: () => void; message?: string }) {
  return (
    <>
      <h2 id={detailTitleId} tabIndex={-1} className="mb-3 text-title text-ink">
        {onRetry ? 'The job could not be loaded' : 'This job has left the queue'}
      </h2>
      <Notice
        state={onRetry ? 'failed' : 'idle'}
        title={onRetry ? 'Not loaded' : 'Not in the queue'}
        role={onRetry ? 'alert' : undefined}
        actions={
          onRetry ? (
            <Button size="sm" icon="retry" onClick={onRetry}>
              Try again
            </Button>
          ) : (
            <Link
              to="/history"
              className="text-ink underline decoration-mute underline-offset-3 hover:decoration-current"
            >
              Open History
            </Link>
          )
        }
      >
        {onRetry ? message : 'It finished or was deleted. Finished jobs are in History.'}
      </Notice>
    </>
  )
}

function DetailBody(props: Props & { detail: JobDetail; job: Job }) {
  const { detail, job, queuePaused, disabled } = props
  const actions = useJobActions()
  const servers = useServers()
  const [confirming, setConfirming] = useState(false)
  const [withFiles, setWithFiles] = useState(false)
  const heading = useRef<HTMLHeadingElement>(null)
  const deleteButton = useRef<HTMLButtonElement>(null)
  const cancelButton = useRef<HTMLButtonElement>(null)
  // The confirm group mounts or unmounts with this render: focus moves after it.
  const focusLater = (button: RefObject<HTMLButtonElement | null>) => {
    requestAnimationFrame(() => button.current?.focus())
  }
  const running = isRunning(job, queuePaused)
  const place = placeInLine(job, props.jobs)
  const isPaused = job.state === 'paused'
  const finished = isFinished(job.state)

  // On a narrow screen the detail replaces the list, so focus moves to it.
  // The page mounts the pane there only while a job is open (useNarrow).
  useEffect(() => {
    if (window.matchMedia(narrowQuery).matches) {
      heading.current?.focus({ preventScroll: true })
      window.scrollTo(0, 0)
    }
  }, [job.id])

  const note =
    job.state === 'queued'
      ? place
      : job.state === 'paused'
        ? job.doneBytes === 0
          ? 'paused'
          : `Paused at ${percent(job.sizeBytes === 0 ? 0 : job.doneBytes / job.sizeBytes)}`
        : job.state === 'downloading'
          ? queuePaused
            ? `${percent(job.sizeBytes === 0 ? 0 : job.doneBytes / job.sizeBytes)} · waiting`
            : runLine(job)
          : isPostProcessing(job.state)
            ? job.stageProgress === null
              ? 'working'
              : percent(job.stageProgress)
            : ''

  const closeConfirm = () => {
    setConfirming(false)
    setWithFiles(false)
    focusLater(deleteButton)
  }

  return (
    <>
      <div className="flex items-start gap-3 max-[759px]:flex-wrap">
        <div className="min-w-0 flex-1">
          <h2
            id={detailTitleId}
            ref={heading}
            tabIndex={-1}
            className="text-title text-ink [overflow-wrap:anywhere] focus-visible:outline-offset-4"
          >
            {breakName(job.name)}
          </h2>
          <p className="mt-1 text-small text-mute">
            {formatBytes(job.sizeBytes)} · {job.category} · {sourceLabels[job.source]}
          </p>
        </div>
        {!finished && (
          <div className="flex flex-wrap justify-end gap-2 max-[759px]:w-full max-[759px]:justify-start">
            {canTogglePause(job) && (
              <Button
                size="sm"
                icon={isPaused ? 'play' : 'pause'}
                disabled={disabled}
                onClick={() => void actions.togglePause(job)}
              >
                {isPaused ? 'Resume' : 'Pause'}
              </Button>
            )}
            <Button
              size="sm"
              icon="arrowUp"
              disabled={disabled || job.position === 0}
              onClick={() => void actions.move(job, 'top', props.jobs.length)}
            >
              Move to top
            </Button>
            <Button
              ref={deleteButton}
              size="sm"
              variant="outline"
              disabled={disabled}
              aria-expanded={confirming}
              onClick={() => {
                setConfirming(true)
                focusLater(cancelButton)
              }}
            >
              Delete…
            </Button>
          </div>
        )}
      </div>

      {confirming && !finished && (
        <div
          role="group"
          aria-label="Delete this job"
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              e.preventDefault()
              closeConfirm()
            }
          }}
          className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-control bg-deep px-3 py-2.5 text-small text-ink-2"
        >
          <span>Delete this job from the queue?</span>
          <Checkbox
            label="Also delete downloaded files"
            checked={withFiles}
            onChange={(e) => {
              setWithFiles(e.target.checked)
            }}
          />
          <Button
            size="sm"
            variant="danger"
            icon="trash"
            disabled={disabled}
            onClick={() => {
              const files = withFiles
              setConfirming(false)
              setWithFiles(false)
              void actions.remove([job], files).then((removed) => {
                if (removed) {
                  props.onDeleted()
                } else {
                  focusLater(deleteButton)
                }
              })
            }}
          >
            Delete job
          </Button>
          <Button ref={cancelButton} size="sm" variant="ghost" onClick={closeConfirm}>
            Cancel
          </Button>
        </div>
      )}

      {job.pausedReason && (
        <div className="mt-4">
          <Notice
            state="paused"
            title="Paused by Downstream"
            role="status"
            actions={
              <Button
                size="sm"
                icon="play"
                disabled={disabled}
                onClick={() => void actions.setPaused([job], false)}
              >
                Resume job
              </Button>
            }
          >
            {job.pausedReason} Check its files, then resume.
          </Notice>
        </div>
      )}

      <div className="mt-4 mb-5">
        <StageRoute job={job} stages={detail.stages} note={note} running={running} />
      </div>
      <Facts job={job} files={detail.files.length} place={place} queuePaused={queuePaused} />
      <ServersPart detail={detail} job={job} servers={servers.data} />
      <DetailTabs
        key={job.id}
        tabs={[
          {
            id: 'files',
            label: `Files · ${String(detail.files.length)}`,
            panel: (
              <FilesPart
                files={detail.files}
                job={job}
                running={running && job.state === 'downloading'}
              />
            ),
          },
          { id: 'log', label: 'Log', panel: <LogPart log={detail.log} /> },
        ]}
      />
    </>
  )
}
