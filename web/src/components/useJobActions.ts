import { ApiError } from '../api/client'
import { useDeleteJob, useUpdateJob } from '../api/mutations'
import type { Job } from '../api/types'
import { canTogglePause } from '../lib/jobState'
import { useToast } from './ui/toastContext'

export type MoveTarget = 'top' | 'up' | 'down' | 'bottom'

function targetPosition(job: Job, move: MoveTarget, count: number): number {
  switch (move) {
    case 'top':
      return 0
    case 'up':
      return Math.max(0, job.position - 1)
    case 'down':
      return Math.min(count - 1, job.position + 1)
    case 'bottom':
      return count - 1
  }
}

/** Queue writes with error toasts. Shared by the queue page and the job drawer. */
export function useJobActions() {
  const update = useUpdateJob()
  const del = useDeleteJob()
  const toast = useToast()

  const fail = (title: string, err: unknown) => {
    toast.show({
      tone: 'error',
      title,
      detail:
        err instanceof ApiError && err.status === 0
          ? `${err.message} Try again once the connection is back.`
          : err instanceof Error
            ? err.message
            : 'Try again in a moment.',
    })
  }

  const setPaused = async (jobs: Job[], paused: boolean) => {
    const targets = jobs.filter((j) => canTogglePause(j) && (j.state === 'paused') !== paused)
    const results = await Promise.allSettled(
      targets.map((j) => update.mutateAsync({ id: j.id, paused })),
    )
    const failed = results.find((r) => r.status === 'rejected')
    if (failed) {
      fail(paused ? 'Could not pause' : 'Could not resume', failed.reason)
    }
  }

  const togglePause = (job: Job) => setPaused([job], job.state !== 'paused')

  const move = async (job: Job, to: MoveTarget, count: number) => {
    const position = targetPosition(job, to, count)
    if (position === job.position) {
      return
    }
    try {
      await update.mutateAsync({ id: job.id, position })
    } catch (err) {
      fail('Could not move the job', err)
    }
  }

  /** Moves several jobs to the top and keeps their relative order. */
  const moveToTop = async (jobs: Job[]) => {
    const ordered = [...jobs].sort((a, b) => b.position - a.position)
    try {
      for (const job of ordered) {
        await update.mutateAsync({ id: job.id, position: 0 })
      }
    } catch (err) {
      fail('Could not move the jobs', err)
    }
  }

  const setCategory = async (job: Job, category: string) => {
    try {
      await update.mutateAsync({ id: job.id, category })
    } catch (err) {
      fail('Could not change the category', err)
    }
  }

  const remove = async (jobs: Job[], deleteFiles: boolean): Promise<boolean> => {
    const results = await Promise.allSettled(
      jobs.map((j) => del.mutateAsync({ id: j.id, deleteFiles })),
    )
    const failed = results.find((r) => r.status === 'rejected')
    if (failed) {
      fail('Could not delete', failed.reason)
      return false
    }
    toast.show({
      tone: 'success',
      title: jobs.length === 1 ? 'Deleted 1 job' : `Deleted ${String(jobs.length)} jobs`,
    })
    return true
  }

  return { togglePause, setPaused, move, moveToTop, setCategory, remove }
}
