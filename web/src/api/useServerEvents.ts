import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'

import { applyEvent } from './cache'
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
    let wasConnected = false
    let missedEvents = false
    return client.subscribe(
      (event) => {
        applyEvent(qc, event)
      },
      (state) => {
        qc.setQueryData(queryKeys.connection, state)
        if (state !== 'connected') {
          missedEvents = wasConnected
          return
        }
        wasConnected = true
        // Events during the gap are lost, so refetch whatever is on screen.
        if (missedEvents) {
          missedEvents = false
          void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== 'connection' })
        }
      },
    )
  }, [client, qc])
}
