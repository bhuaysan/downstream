import { useEffect, useState } from 'react'

import { useAuthStore } from '../api/auth'
import { useAuthInfo } from '../api/queries'
import { Skeleton } from '../components/ui/Skeleton'
import { KeyForm } from './login/KeyForm'
import { PasswordForm } from './login/PasswordForm'
import { quietLink, SoloHeading, SoloLayout } from './onboarding/SoloLayout'

// Full-screen login. By default the user name and password form; the API key
// is the fallback, and the only way in while no user is set up (mode apikey).
export function LoginPage() {
  const auth = useAuthStore()
  const info = useAuthInfo()
  const [useKey, setUseKey] = useState(false)
  const mode = info.data?.mode

  // The login was switched off, or reset to a fresh install, since this page
  // was reached: there is nothing to log in to.
  useEffect(() => {
    if (mode === 'off') {
      auth.set('in')
    } else if (mode === 'setup') {
      auth.set('setup')
    }
  }, [mode, auth])

  if (info.isPending) {
    return (
      <SoloLayout>
        <div aria-busy="true" aria-label="Loading" className="flex flex-col gap-3">
          <Skeleton className="h-8 w-1/3" />
          <Skeleton className="h-5 w-full max-w-[480px]" />
        </div>
      </SoloLayout>
    )
  }

  // Without an answer the password form is shown; its first submit says
  // whether the daemon can be reached.
  const keyOnly = mode === 'apikey'
  const keyForm = keyOnly || useKey
  return (
    <SoloLayout>
      <SoloHeading title="Log in">This browser has no session yet, or it ended.</SoloHeading>
      {keyForm ? (
        <KeyForm
          hint={
            keyOnly
              ? 'You can set up a user name and password in Settings, under Login.'
              : undefined
          }
        />
      ) : (
        <PasswordForm />
      )}
      {!keyOnly && (
        <p className="mt-6">
          <button
            type="button"
            className={quietLink}
            onClick={() => {
              setUseKey(!useKey)
            }}
          >
            {useKey ? 'Log in with a user name and password' : 'Log in with the API key instead'}
          </button>
        </p>
      )}
    </SoloLayout>
  )
}
