import { useQuery } from '@tanstack/react-query'

import { useApi } from '../../api/useApi'

/** par2, unrar and 7z as the daemon found them at startup. They only change on restart. */
export function useTools() {
  const api = useApi()
  return useQuery({
    queryKey: ['tools'],
    queryFn: ({ signal }) => api.tools(signal),
    staleTime: Infinity,
  })
}
