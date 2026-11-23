import { useNavigate } from '@tanstack/react-router'

import { useDeleteHistoryItem, useRetryJob } from '../../api/mutations'
import { useToast } from '../../components/ui/toastContext'
import type { RetryStage } from '../../components/jobDetail/retryStage'

interface Entry {
  id: string
  name: string
}

/** History writes with their toasts. Shared by the list and the detail drawer. */
export function useHistoryActions() {
  const retryJob = useRetryJob()
  const deleteItem = useDeleteHistoryItem()
  const toast = useToast()
  const navigate = useNavigate()

  const retry = async (entry: Entry, stage: RetryStage): Promise<boolean> => {
    try {
      const job = await retryJob.mutateAsync({ historyId: entry.id, stage })
      toast.show({
        tone: 'success',
        title: `Back in the queue: ${entry.name}`,
        action: {
          label: 'Show in queue',
          onClick: () => {
            void navigate({ to: '/queue/$jobId', params: { jobId: job.id } })
          },
        },
      })
      return true
    } catch (err) {
      toast.show({
        tone: 'error',
        title: 'Could not retry the job',
        detail: err instanceof Error ? err.message : 'Try again in a moment.',
      })
      return false
    }
  }

  const remove = async (entries: Entry[], deleteFiles: boolean): Promise<boolean> => {
    const results = await Promise.allSettled(
      entries.map((e) => deleteItem.mutateAsync({ id: e.id, deleteFiles })),
    )
    const failed = results.find((r) => r.status === 'rejected')
    if (failed) {
      toast.show({
        tone: 'error',
        title: 'Could not delete the entry',
        detail: failed.reason instanceof Error ? failed.reason.message : 'Try again in a moment.',
      })
      return false
    }
    toast.show({
      tone: 'success',
      title: deleteFiles ? 'Deleted the entry and its files' : 'Deleted the entry',
    })
    return true
  }

  return { retry, remove }
}
