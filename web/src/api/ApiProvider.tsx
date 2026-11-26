import type { ReactNode } from 'react'

import type { ApiClient } from './ApiClient'
import { ApiContext, AuthContext } from './apiContext'
import type { AuthStore } from './auth'

export function ApiProvider({
  client,
  auth,
  children,
}: {
  client: ApiClient
  auth: AuthStore
  children: ReactNode
}) {
  return (
    <ApiContext value={client}>
      <AuthContext value={auth}>{children}</AuthContext>
    </ApiContext>
  )
}
