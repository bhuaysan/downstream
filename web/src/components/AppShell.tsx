import { useEffect, type JSX } from 'react'

import { useAuth, useAuthStore, isUnauthorized } from '../api/auth'
import { useApi } from '../api/useApi'
import { LoginPage } from '../pages/LoginPage'
import { Shell } from './shell/Shell'

// Gate: the shell, its data hooks and the event stream exist only while
// logged in, so logging out closes the stream by unmounting.
export function AppShell(): JSX.Element {
  const auth = useAuth()
  const store = useAuthStore()
  const client = useApi()

  useEffect(() => {
    if (store.get() !== 'checking') {
      return
    }
    const abort = new AbortController()
    client.session(abort.signal).then(
      () => {
        store.set('in')
      },
      (err: unknown) => {
        if (abort.signal.aborted) {
          return
        }
        // Daemon down or failing: show the shell, whose banner says so. The
        // stream's probe moves on to the login once the daemon answers 401.
        store.set(isUnauthorized(err) ? 'out' : 'in')
      },
    )
    return () => {
      abort.abort()
    }
  }, [client, store])

  if (auth === 'checking') {
    return <div className="h-dvh bg-page" />
  }
  if (auth === 'out') {
    return <LoginPage />
  }
  return <Shell />
}
