import { Link } from '@tanstack/react-router'

import { ApiError } from '../../api/client'
import { useJob } from '../../api/queries'
import type { HistoryItem, JobDetail, RetryStage } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { buttonClasses } from '../../components/ui/buttonClasses'
import { Notice } from '../../components/ui/Notice'
import { Skeleton } from '../../components/ui/Skeleton'
import { breakName } from '../../lib/breakName'
import { isFinished } from '../../lib/jobState'
import { HistoryDetail } from './HistoryDetail'
import { detailIdFor } from './detailId'

/** A history entry built from its job detail, for an entry that is not in the loaded list. */
function itemFromDetail(detail: JobDetail): HistoryItem {
  const { job, stages } = detail
  const failed = job.state === 'failed'
  const work = stages.filter((s) => s.stage !== 'completed' && s.stage !== 'failed')
  const last = stages.at(-1)
  return {
    id: job.id,
    name: job.name,
    category: job.category,
    status: failed ? 'failed' : 'completed',
    sizeBytes: job.sizeBytes,
    finishedAt: last?.startedAt ?? job.addedAt,
    // Only the stages that worked: a retried job's closed "failed" stage
    // lasts as long as it sat in the history.
    durationSeconds: work.reduce((sum, s) => sum + (s.durationSeconds ?? 0), 0),
    outputPath: detail.outputPath,
    failureReason: detail.failureReason,
    failedStage: failed ? (work.at(-1)?.stage ?? null) : null,
    retryStages: detail.retryStages,
  }
}

interface Props {
  jobId: string
  disabled: boolean
  confirming: boolean
  onConfirmChange: (open: boolean) => void
  onClose: () => void
  onRetry: (item: HistoryItem, stage: RetryStage) => Promise<void>
  onDelete: (item: HistoryItem, deleteFiles: boolean) => Promise<void>
}

/**
 * /history/<id> for an entry the list has not loaded: an older one further
 * down, one outside the filters, or one that is gone. It shows above the
 * list with its own heading.
 */
export function HistoryDeepLink(props: Props) {
  const job = useJob(props.jobId)
  if (job.isPending) {
    return (
      <div aria-busy="true" aria-label="Loading the entry" className="mb-6 flex flex-col gap-3">
        <Skeleton className="h-5 w-2/3" />
        <Skeleton className="h-3 w-full" />
      </div>
    )
  }
  const close = (
    <Button size="sm" variant="outline" onClick={props.onClose}>
      Close
    </Button>
  )
  if (job.isError) {
    const gone = job.error instanceof ApiError && job.error.status === 404
    return (
      <div className="mb-6">
        <Notice
          role="alert"
          state="failed"
          title={gone ? 'Not in the history' : 'Could not load the entry'}
          actions={
            <>
              {!gone && (
                <Button
                  size="sm"
                  onClick={() => {
                    void job.refetch()
                  }}
                >
                  Try again
                </Button>
              )}
              {close}
            </>
          }
        >
          {job.error.message}
        </Notice>
      </div>
    )
  }
  if (!isFinished(job.data.job.state)) {
    return (
      <div className="mb-6">
        <Notice
          role="status"
          state="running"
          title="Still in the queue"
          actions={
            <>
              <Link
                to="/queue/$jobId"
                params={{ jobId: props.jobId }}
                className={buttonClasses('secondary', 'sm')}
              >
                Open in Queue
              </Link>
              {close}
            </>
          }
        >
          This job has not finished yet.
        </Notice>
      </div>
    )
  }
  const item = itemFromDetail(job.data)
  return (
    <section
      id={detailIdFor(item.id)}
      aria-label={`Details for ${item.name}`}
      data-detail-for={item.id}
      className="mb-6 border-b border-hair"
    >
      <div className="flex items-start justify-between gap-4">
        <h2 className="min-w-0 text-title text-ink [overflow-wrap:anywhere]">
          {breakName(item.name)}
        </h2>
        {close}
      </div>
      <HistoryDetail
        item={item}
        disabled={props.disabled}
        confirming={props.confirming}
        // The page hides this panel while a retry or delete runs for it.
        busy={null}
        onConfirmChange={props.onConfirmChange}
        onRetry={(stage) => props.onRetry(item, stage)}
        onDelete={(files) => props.onDelete(item, files)}
      />
    </section>
  )
}
