import { useState } from 'react'

import { useJob } from '../api/queries'
import type { Job, JobDetail } from '../api/types'
import { useConnection } from '../api/useConnection'
import { formatBytes, formatDuration, formatSpeed } from '../lib/format'
import {
  canTogglePause,
  dotFor,
  isPostProcessing,
  jobProgress,
  missingLabel,
  percent,
  stateLabels,
} from '../lib/jobState'
import { DeleteJobsDialog } from './DeleteJobsDialog'
import { FilesSection, ServersSection } from './jobDetail/FilesSection'
import { FailureSection, OutputSection } from './jobDetail/OutcomeSections'
import { retryLabels, retryStageFor, type RetryStage } from './jobDetail/retryStage'
import { LogSection, StagesSection } from './jobDetail/StagesSection'
import { Badge, StatusDot } from './ui/Badge'
import { Button } from './ui/Button'
import { Dialog } from './ui/Dialog'
import { Icon } from './ui/Icon'
import { ProgressBar } from './ui/ProgressBar'
import { Skeleton } from './ui/Skeleton'
import { useJobActions } from './useJobActions'

interface Props {
  /** The job to show; the drawer is open while this is set. */
  jobId: string | null
  onClose: () => void
  /** History only: restart a failed job. Shows the retry buttons for failed jobs. */
  onRetry?: (job: Job, stage: RetryStage) => void
  /** History only: delete the entry. Replaces the queue delete and shows it for finished jobs. */
  onRemove?: (job: Job, deleteFiles: boolean) => Promise<boolean>
}

type DrawerActions = Pick<Props, 'onRetry' | 'onRemove'>

export function JobDetailDrawer({ jobId, onClose, onRetry, onRemove }: Props) {
  const query = useJob(jobId)
  return (
    <Dialog variant="drawer" open={jobId !== null} onClose={onClose} title="Job details">
      {query.data ? (
        <DrawerBody detail={query.data} onClose={onClose} onRetry={onRetry} onRemove={onRemove} />
      ) : query.isError ? (
        <div
          role="alert"
          className="flex flex-col items-start gap-3 rounded-lg border border-danger/40 bg-danger/10 px-4 py-3 text-sm"
        >
          <p>The job could not be loaded: {query.error.message}</p>
          <div className="flex gap-2">
            <Button
              size="sm"
              icon="retry"
              onClick={() => {
                void query.refetch()
              }}
            >
              Try again
            </Button>
            <Button size="sm" onClick={onClose}>
              Close
            </Button>
          </div>
        </div>
      ) : (
        <div aria-busy="true" aria-label="Loading the job" className="flex flex-col gap-4">
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-1.5 w-full" />
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-32 w-full" />
        </div>
      )}
    </Dialog>
  )
}

function DrawerBody({
  detail,
  onClose,
  onRetry,
  onRemove,
}: DrawerActions & { detail: JobDetail; onClose: () => void }) {
  const { job } = detail
  const actions = useJobActions()
  const offline = useConnection() === 'offline'
  const [confirmDelete, setConfirmDelete] = useState(false)
  const progress = jobProgress(job)
  const missing = missingLabel(job)
  const inQueue = job.state !== 'completed' && job.state !== 'failed'
  const failedStage = detail.stages[detail.stages.length - 1]?.stage
  const retryStage = retryStageFor(failedStage)

  return (
    <div className="flex flex-col gap-5">
      <div>
        <p className="font-mono text-sm break-all">{job.name}</p>
        <div className="mt-2 flex flex-wrap items-center gap-2 text-sm">
          <span className="inline-flex items-center gap-2">
            <StatusDot state={dotFor(job.state)} />
            {stateLabels[job.state]}
          </span>
          <Badge>{job.category}</Badge>
          <Badge>{sourceLabels[job.source]}</Badge>
        </div>
      </div>

      {inQueue && (
        <div className="flex flex-col gap-2">
          <ProgressBar value={progress.value} tone={progress.tone} label="Progress" />
          <p className="flex flex-wrap gap-x-3 font-mono text-xs text-muted">
            <span>{percent(progress.value)}</span>
            <span>
              {isPostProcessing(job.state)
                ? formatBytes(job.sizeBytes)
                : `${formatBytes(job.doneBytes)} / ${formatBytes(job.sizeBytes)}`}
            </span>
            {job.state === 'downloading' && job.speed > 0 && <span>{formatSpeed(job.speed)}</span>}
            {job.state === 'downloading' && job.etaSeconds !== null && (
              <span>{formatDuration(job.etaSeconds)} left</span>
            )}
          </p>
          {missing && (
            <p className="flex items-center gap-1 text-xs text-warn">
              <Icon name="alert" size={12} />
              {missing}
            </p>
          )}
          <div className="mt-1 flex gap-2">
            {canTogglePause(job) && (
              <Button
                size="sm"
                icon={job.state === 'paused' ? 'play' : 'pause'}
                disabled={offline}
                onClick={() => void actions.togglePause(job)}
              >
                {job.state === 'paused' ? 'Resume' : 'Pause'}
              </Button>
            )}
            <Button
              size="sm"
              variant="danger"
              icon="trash"
              disabled={offline}
              onClick={() => {
                setConfirmDelete(true)
              }}
            >
              Delete
            </Button>
          </div>
        </div>
      )}

      {!inQueue && onRemove && (
        <div className="flex flex-wrap gap-2">
          {job.state === 'failed' && onRetry && (
            <>
              <Button
                size="sm"
                variant="primary"
                icon="retry"
                disabled={offline}
                onClick={() => {
                  onRetry(job, retryStage)
                }}
              >
                {retryLabels[retryStage]}
              </Button>
              {retryStage !== 'download' && (
                <Button
                  size="sm"
                  icon="retry"
                  disabled={offline}
                  onClick={() => {
                    onRetry(job, 'download')
                  }}
                >
                  Retry from download
                </Button>
              )}
            </>
          )}
          <Button
            size="sm"
            variant="danger"
            icon="trash"
            disabled={offline}
            onClick={() => {
              setConfirmDelete(true)
            }}
          >
            Delete entry
          </Button>
        </div>
      )}

      {job.state === 'failed' && <FailureSection detail={detail} />}
      {job.state === 'completed' && <OutputSection detail={detail} />}
      <StagesSection job={job} stages={detail.stages} />
      <FilesSection files={detail.files} />
      <ServersSection servers={detail.servers} />
      <LogSection log={detail.log} />

      <DeleteJobsDialog
        jobs={confirmDelete ? [job] : []}
        fromHistory={onRemove !== undefined}
        onClose={() => {
          setConfirmDelete(false)
        }}
        onConfirm={(deleteFiles) => {
          setConfirmDelete(false)
          const removed = onRemove ? onRemove(job, deleteFiles) : actions.remove([job], deleteFiles)
          void removed.then((done) => {
            if (done) {
              onClose()
            }
          })
        }}
      />
    </div>
  )
}

const sourceLabels = {
  search: 'from search',
  upload: 'uploaded',
  url: 'from link',
  watch: 'from watch folder',
} as const
