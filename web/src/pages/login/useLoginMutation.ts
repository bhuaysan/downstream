import { useMutation, useQueryClient } from '@tanstack/react-query'

import { useAuthStore } from '../../api/auth'
import { ApiError, unreachableMessage } from '../../api/client'
import type { LoginCredentials } from '../../api/types'
import { useApi } from '../../api/useApi'

/** The text under the field: 401 gets the form's own short text, the rest the daemon's. */
export function loginError(err: unknown, wrong: string): string {
  if (err instanceof ApiError) {
    if (err.status === 401) {
      return wrong
    }
    if (err.status === 0) {
      return unreachableMessage
    }
  }
  return err instanceof Error ? err.message : 'Could not log in.'
}

/** POST /api/session; a success opens the app and refetches everything. */
export function useLoginMutation(handlers: { onError: () => void; onSettled: () => void }) {
  const client = useApi()
  const auth = useAuthStore()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (credentials: LoginCredentials) => client.login(credentials),
    onSuccess: () => {
      auth.set('in')
      void qc.invalidateQueries()
    },
    onError: handlers.onError,
    onSettled: handlers.onSettled,
  })
}
