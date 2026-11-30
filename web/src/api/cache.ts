import type { InfiniteData, QueryClient } from '@tanstack/react-query'

import { queryKeys } from './queryKeys'
import type {
  HistoryPage,
  Job,
  JobDetail,
  QueueSnapshot,
  SearchSnapshot,
  ServerEvent,
  Status,
} from './types'

function byPosition(a: Job, b: Job): number {
  return a.position - b.position
}

/** A finished job leaves the queue; it shows up in the history instead. */
export function isFinished(state: Job['state']): boolean {
  return state === 'completed' || state === 'failed'
}

export function upsertJob(qc: QueryClient, job: Job): void {
  if (isFinished(job.state)) {
    removeJob(qc, job.id)
  } else {
    qc.setQueryData<QueueSnapshot>(queryKeys.queue, (queue) => {
      if (!queue) {
        return queue
      }
      const jobs = queue.jobs.some((j) => j.id === job.id)
        ? queue.jobs.map((j) => (j.id === job.id ? job : j))
        : [...queue.jobs, job]
      return { ...queue, jobs: jobs.sort(byPosition) }
    })
  }
  const key = queryKeys.job(job.id)
  const detail = qc.getQueryData<JobDetail>(key)
  if (detail) {
    qc.setQueryData<JobDetail>(key, { ...detail, job })
    // Stages, files and the log only arrive with the detail, so a new
    // state means the open drawer has to fetch them again.
    if (detail.job.state !== job.state) {
      void qc.invalidateQueries({ queryKey: key })
    }
  }
}

/** Stores a search snapshot unless the cache already holds a newer one. */
export function putSnapshot(qc: QueryClient, snapshot: SearchSnapshot): void {
  qc.setQueryData<SearchSnapshot>(queryKeys.search(snapshot.id), (cached) =>
    cached && cached.revision > snapshot.revision ? cached : snapshot,
  )
}

/**
 * A finished job changes the first page of every history list. The pages
 * after it are dropped, not refetched: their cursor is the last entry of the
 * old first page, so a refetched first page would leave that entry out. The
 * invalidation then refetches the first page of each list.
 */
export function refreshHistory(qc: QueryClient): void {
  qc.setQueriesData<InfiniteData<HistoryPage>>({ queryKey: queryKeys.historyAll }, (data) =>
    data && data.pages.length > 1
      ? { pages: data.pages.slice(0, 1), pageParams: data.pageParams.slice(0, 1) }
      : data,
  )
  void qc.invalidateQueries({ queryKey: queryKeys.historyAll })
}

/** Positions are renumbered so they stay 0..n-1 after a removal. */
export function removeJob(qc: QueryClient, id: string): void {
  qc.setQueryData<QueueSnapshot>(queryKeys.queue, (queue) => {
    if (!queue) {
      return queue
    }
    const jobs = queue.jobs
      .filter((j) => j.id !== id)
      .sort(byPosition)
      .map((j, position) => (j.position === position ? j : { ...j, position }))
    return { ...queue, jobs }
  })
}

export function setPaused(qc: QueryClient, paused: boolean): void {
  qc.setQueryData<QueueSnapshot>(queryKeys.queue, (queue) => (queue ? { ...queue, paused } : queue))
  qc.setQueryData<Status>(queryKeys.status, (status) => (status ? { ...status, paused } : status))
}

/** Writes one server event into the cache. */
export function applyEvent(qc: QueryClient, event: ServerEvent): void {
  switch (event.type) {
    case 'status':
      qc.setQueryData(queryKeys.status, event.data)
      break
    case 'job.updated':
      upsertJob(qc, event.data)
      break
    case 'job.removed':
      removeJob(qc, event.data.id)
      break
    case 'queue.paused':
      setPaused(qc, event.data.paused)
      break
    case 'history.added':
      refreshHistory(qc)
      // The daemon never sends a final job.updated; refetch an open detail.
      void qc.invalidateQueries({ queryKey: queryKeys.job(event.data.id) })
      break
    case 'search.snapshot':
      putSnapshot(qc, event.data)
      break
  }
}
