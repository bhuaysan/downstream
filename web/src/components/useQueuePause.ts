import { ApiError } from '../api/client'
import { useSetQueuePaused } from '../api/mutations'
import { useConnection } from '../api/useConnection'
import { useToast } from './ui/toastContext'

/**
 * Global pause and resume for every place that offers it (the p key, the
 * status line, the queue header and banners). Disabled while Downstream
 * cannot be reached; a failed request says so in a toast.
 */
export function useQueuePause() {
  const mutation = useSetQueuePaused()
  const toast = useToast()
  const offline = useConnection() === 'offline'
  return {
    disabled: offline,
    setPaused: (paused: boolean) => {
      if (offline) {
        return
      }
      mutation.mutate(paused, {
        onError: (err) => {
          toast.show({
            tone: 'error',
            title: paused ? 'Could not pause downloads' : 'Could not resume downloads',
            detail:
              err instanceof ApiError && err.status === 0
                ? `${err.message} Try again once the connection is back.`
                : err.message,
          })
        },
      })
    },
  }
}
