import { useMutation, useQueryClient } from '@tanstack/react-query'

import { putSnapshot, removeJob, setPaused, upsertJob } from './cache'
import { queryKeys } from './queryKeys'
import type { AddNzbRequest, GrabRequest, RetryStage, SearchSort } from './types'
import { useApi } from './useApi'

// Queue, history and search writes. The event stream usually delivers the
// same change a moment later; applying it here keeps the UI instant and the
// updates are idempotent.

export function useSetQueuePaused() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (paused: boolean) => api.setQueuePaused(paused),
    onSuccess: (_, paused) => {
      setPaused(qc, paused)
    },
  })
}

export function useUpdateJob() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: string; paused?: boolean; position?: number; category?: string }) => {
      const { id, ...patch } = v
      return api.updateJob(id, patch)
    },
    onSuccess: (job) => {
      // A reorder changes other jobs too; their job.updated events (or one
      // queue.changed) follow on the stream.
      upsertJob(qc, job)
    },
  })
}

export function useDeleteJob() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: string; deleteFiles: boolean }) =>
      api.deleteJob(v.id, { deleteFiles: v.deleteFiles }),
    onSuccess: (_, v) => {
      removeJob(qc, v.id)
      void qc.invalidateQueries({ queryKey: queryKeys.status })
    },
  })
}

export function useAddNzb() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (req: AddNzbRequest) => api.addNzb(req),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.queue }),
  })
}

export function useRetryJob() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { historyId: string; stage?: RetryStage }) =>
      api.retryJob(v.historyId, { stage: v.stage }),
    onSuccess: async (job) => {
      upsertJob(qc, job)
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.historyAll }),
        qc.invalidateQueries({ queryKey: queryKeys.queue }),
      ])
    },
  })
}

export function useDeleteHistoryItem() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: string; deleteFiles: boolean }) =>
      api.deleteHistoryItem(v.id, { deleteFiles: v.deleteFiles }),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.historyAll }),
  })
}

/** Resolves to the first snapshot; the rest arrive as search.snapshot events. */
export function useStartSearch() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { query: string; sort: SearchSort }) => api.startSearch(v.query, v.sort),
    onSuccess: (snapshot) => {
      putSnapshot(qc, snapshot)
      // On a page load the event stream may connect between this POST and its
      // answer: its refetch then ran before this snapshot was cached, and a fast
      // indexer's events were sent before the stream was there. One GET when
      // the search is still running closes that gap; events carry it from there.
      if (snapshot.running) {
        void qc.invalidateQueries({ queryKey: queryKeys.search(snapshot.id) })
      }
      void qc.invalidateQueries({ queryKey: queryKeys.recentSearches })
    },
  })
}

export function useRetryIndexer() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { searchId: string; indexerId: string }) =>
      api.retryIndexer(v.searchId, v.indexerId),
    onSuccess: (snapshot) => {
      putSnapshot(qc, snapshot)
    },
  })
}

export function useGrab() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (req: GrabRequest) => api.grab(req),
    onSuccess: (job) => {
      upsertJob(qc, job)
      void qc.invalidateQueries({ queryKey: queryKeys.queue })
      void qc.invalidateQueries({ queryKey: ['search'] })
    },
  })
}
