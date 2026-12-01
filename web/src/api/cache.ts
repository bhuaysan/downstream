import type { InfiniteData, QueryClient } from '@tanstack/react-query'

import { queryKeys } from './queryKeys'
import type {
  HistoryPage,
  Job,
  JobDetail,
  Numbered,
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

/**
 * The highest `seq` of a queue event applied to this cache (docs/api.md,
 * Events). It is kept outside the query cache: it must outlive the queue
 * query's garbage collection, and events count even while no queue is cached.
 */
const queueSeqs = new WeakMap<QueryClient, number>()

/** The highest queue event `seq` seen; 0 before the first one. */
export function queueSeq(qc: QueryClient): number {
  return queueSeqs.get(qc) ?? 0
}

function noteQueueSeq(qc: QueryClient, seq: number): void {
  if (seq > queueSeq(qc)) {
    queueSeqs.set(qc, seq)
  }
}

/**
 * Queue caches that may lack events: the stream was down, or a
 * queue.changed stood in for the job events. Until a fetched snapshot is
 * accepted, such a cache must not win over a fetched one.
 */
const staleQueues = new WeakSet<QueryClient>()

/**
 * Forgets the numbers seen and marks the cached queue as incomplete. Called
 * when the event stream (re)opens: a restarted daemon numbers from 1 again,
 * and events sent while the stream was down are lost.
 */
export function resetQueueSeq(qc: QueryClient): void {
  queueSeqs.delete(qc)
  staleQueues.add(qc)
}

/**
 * Keeps a fetched queue unless it is older than an event already applied:
 * a GET that answers late would bring back a finished job or drop a new one.
 * The cached queue then holds every event since, so it stays. Returns null
 * when the fetched queue is older and the cache cannot stand in for it
 * (nothing cached, or the cache is incomplete), so the caller fetches again.
 */
export function freshQueue(qc: QueryClient, fetched: QueueSnapshot): QueueSnapshot | null {
  if (fetched.seq >= queueSeq(qc)) {
    staleQueues.delete(qc)
    return fetched
  }
  if (staleQueues.has(qc)) {
    return null
  }
  return qc.getQueryData<QueueSnapshot>(queryKeys.queue) ?? null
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
    case 'job.updated': {
      noteQueueSeq(qc, event.data.seq)
      // The number belongs to the event, not to the cached job.
      const job: Job & Partial<Numbered> = { ...event.data }
      delete job.seq
      upsertJob(qc, job)
      break
    }
    case 'job.removed':
      noteQueueSeq(qc, event.data.seq)
      removeJob(qc, event.data.id)
      break
    case 'queue.paused':
      noteQueueSeq(qc, event.data.seq)
      setPaused(qc, event.data.paused)
      break
    case 'queue.changed':
      // Many jobs changed at once (a reorder, a category rename); the daemon
      // sends this instead of one job.updated each.
      noteQueueSeq(qc, event.data.seq)
      staleQueues.add(qc)
      void qc.invalidateQueries({ queryKey: queryKeys.queue })
      void qc.invalidateQueries({ queryKey: queryKeys.jobAll })
      break
    case 'history.added':
      refreshHistory(qc)
      void qc.invalidateQueries({ queryKey: queryKeys.statsAll })
      // The daemon never sends a final job.updated; refetch an open detail.
      void qc.invalidateQueries({ queryKey: queryKeys.job(event.data.id) })
      break
    case 'search.snapshot':
      putSnapshot(qc, event.data)
      break
  }
}
