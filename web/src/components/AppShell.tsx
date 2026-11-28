import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, type JSX } from 'react'

import { useAuth, useAuthStore, isUnauthorized } from '../api/auth'
import { queryKeys } from '../api/queryKeys'
import { useApi } from '../api/useApi'
import { LoginPage } from '../pages/LoginPage'
import { Shell } from './shell/Shell'

// Gate: the shell, its data hooks and the event stream exist only while
// logged in, so logging out closes the stream by unmounting.
export function AppShell(): JSX.Element {
  const auth = useAuth()
  const store = useAuthStore()
  const client = useApi()
  const qc = useQueryClient()
  const navigate = useNavigate()

  useEffect(() => {
    if (store.get() !== 'checking') {
      return
    }
    const abort = new AbortController()
    const checkSession = () =>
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
    client.authInfo(abort.signal).then(
      (info) => {
        qc.setQueryData(queryKeys.authInfo, info)
        if (info.mode === 'off') {
          store.set('in')
        } else if (info.mode === 'setup') {
          store.set('setup')
        } else {
          void checkSession()
        }
      },
      () => {
        // No answer: the session check decides, as before the login modes.
        if (!abort.signal.aborted) {
          void checkSession()
        }
      },
    )
    return () => {
      abort.abort()
    }
  }, [client, store, qc])

  // A fresh install has nothing to show but the setup.
  useEffect(() => {
    if (auth === 'setup') {
      void navigate({ to: '/welcome', replace: true })
    }
  }, [auth, navigate])

  if (auth === 'checking') {
    return <div className="h-dvh bg-page" />
  }
  if (auth === 'out') {
    return <LoginPage />
  }
  return <Shell setup={auth === 'setup'} />
}
