import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'

import { applyEvent, resetQueueSeq } from './cache'
import { queryKeys } from './queryKeys'
import { useApi } from './useApi'

/**
 * Subscribes to the event stream and writes every event into the query
 * cache. Mount it once, in the app shell.
 */
export function useServerEvents(): void {
  const client = useApi()
  const qc = useQueryClient()

  useEffect(() => {
    // A stale 'offline' from before a logout must not show after a re-login.
    qc.setQueryData(queryKeys.connection, 'connecting')
    return client.subscribe(
      (event) => {
        applyEvent(qc, event)
      },
      (state) => {
        qc.setQueryData(queryKeys.connection, state)
        // Events sent before this connection opened are lost: on the first
        // connect those since the first fetch, on a reconnect those during
        // the gap. Refetch whatever is on screen either way. The queue event
        // numbers start afresh: the daemon may have restarted.
        if (state === 'connected') {
          resetQueueSeq(qc)
          void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== 'connection' })
        }
      },
    )
  }, [client, qc])
}
