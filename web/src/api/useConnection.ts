import { useQuery } from '@tanstack/react-query'

import { queryKeys } from './queryKeys'
import type { ConnectionState } from './types'

/**
 * Connection state of the event stream. It lives in the query cache and is
 * written by useServerEvents; the query itself never fetches.
 */
export function useConnection(): ConnectionState {
  const { data } = useQuery<ConnectionState>({
    queryKey: queryKeys.connection,
    queryFn: () => 'reconnecting',
    enabled: false,
    initialData: 'reconnecting',
    staleTime: Infinity,
  })
  return data
}
