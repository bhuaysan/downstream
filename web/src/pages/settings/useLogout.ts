import { useMutation, useQueryClient } from '@tanstack/react-query'

import { useAuthStore } from '../../api/auth'
import { useApi } from '../../api/useApi'
import { useToast } from '../../components/ui/toastContext'

/**
 * Ends the browser session: the cache is cleared so nothing of this session
 * shows after the next login, and the auth store switches to the login page.
 */
export function useLogout() {
  const api = useApi()
  const qc = useQueryClient()
  const auth = useAuthStore()
  const toast = useToast()
  return useMutation({
    mutationFn: () => api.logout(),
    onSuccess: () => {
      qc.clear()
      auth.set('out')
    },
    onError: (e) => {
      toast.show({ tone: 'error', title: 'Could not log out', detail: e.message })
    },
  })
}
