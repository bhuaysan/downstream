import { useMutation, useQueryClient } from '@tanstack/react-query'

import { queryKeys } from './queryKeys'
import type {
  CategoryInput,
  DownloadSettings,
  IndexerInput,
  LoginInput,
  PathsInput,
  ServerInput,
} from './types'
import { useApi } from './useApi'

// Servers and indexers feed the status warnings and the search banner, so
// changing them also refreshes status.

export function useCreateServer() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: ServerInput) => api.createServer(input),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.servers }),
        qc.invalidateQueries({ queryKey: queryKeys.status }),
      ])
    },
  })
}

export function useUpdateServer() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: string; input: ServerInput }) => api.updateServer(v.id, v.input),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.servers }),
        qc.invalidateQueries({ queryKey: queryKeys.status }),
      ])
    },
  })
}

export function useDeleteServer() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.deleteServer(id),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.servers }),
        qc.invalidateQueries({ queryKey: queryKeys.status }),
      ])
    },
  })
}

/** Testing a saved server updates its status and last-tested time. */
export function useTestServer() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (target: { id: string } | { input: ServerInput }) => api.testServer(target),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.servers }),
        qc.invalidateQueries({ queryKey: queryKeys.status }),
      ])
    },
  })
}

export function useCreateIndexer() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: IndexerInput) => api.createIndexer(input),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.indexers }),
  })
}

export function useUpdateIndexer() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: string; input: IndexerInput }) => api.updateIndexer(v.id, v.input),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.indexers }),
  })
}

export function useDeleteIndexer() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.deleteIndexer(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.indexers }),
  })
}

export function useTestIndexer() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (target: { id: string } | { input: IndexerInput }) => api.testIndexer(target),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.indexers }),
  })
}

export function useCreateCategory() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: CategoryInput) => api.createCategory(input),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.categories }),
  })
}

export function useUpdateCategory() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: string; input: CategoryInput }) => api.updateCategory(v.id, v.input),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.categories }),
  })
}

export function useDeleteCategory() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.deleteCategory(id),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.categories }),
        qc.invalidateQueries({ queryKey: queryKeys.queue }),
      ])
    },
  })
}

export function useUpdatePaths() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: PathsInput) => api.updatePaths(input),
    onSuccess: (paths) => {
      qc.setQueryData(queryKeys.paths, paths)
      void qc.invalidateQueries({ queryKey: queryKeys.status })
    },
  })
}

export function useUpdateDownloadSettings() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: DownloadSettings) => api.updateDownloadSettings(input),
    onSuccess: (settings) => {
      qc.setQueryData(queryKeys.downloadSettings, settings)
      void qc.invalidateQueries({ queryKey: queryKeys.status })
    },
  })
}

export function useRegenerateSabnzbdKey() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.regenerateSabnzbdKey(),
    onSuccess: (settings) => {
      qc.setQueryData(queryKeys.sabnzbdSettings, settings)
    },
  })
}

/**
 * Saving the login changes what the login screen and the logout control show,
 * so the auth info is refreshed with the settings.
 */
export function useUpdateLoginSettings() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: LoginInput) => api.updateLoginSettings(input),
    onSuccess: async (settings) => {
      qc.setQueryData(queryKeys.loginSettings, settings)
      await qc.invalidateQueries({ queryKey: queryKeys.authInfo })
    },
  })
}

export function useResetStats() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.resetStats(),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.statsAll }),
  })
}
