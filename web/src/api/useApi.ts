import { useContext } from 'react'

import type { ApiClient } from './ApiClient'
import { ApiContext } from './apiContext'

export function useApi(): ApiClient {
  const client = useContext(ApiContext)
  if (!client) {
    throw new Error('useApi must be used inside <ApiProvider>')
  }
  return client
}
