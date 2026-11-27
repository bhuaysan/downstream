import { useQueryClient, useMutation } from '@tanstack/react-query'
import { useRef, useState, type SubmitEvent } from 'react'

import { ApiError, unreachableMessage } from '../api/client'
import { useAuthStore } from '../api/auth'
import { useApi } from '../api/useApi'
import { Button } from '../components/ui/Button'
import { Field, Input } from '../components/ui/Field'
import { SoloHeading, SoloLayout } from './onboarding/SoloLayout'

function loginError(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.status === 401) {
      return "That API key doesn't match."
    }
    if (err.status === 0) {
      return unreachableMessage
    }
  }
  return err instanceof Error ? err.message : 'Could not log in.'
}

const code = 'rounded-part bg-rise px-1 text-label text-ink'

// Full-screen login. The key lives only in the controlled input and is
// cleared as soon as the request has answered; it is never stored.
export function LoginPage() {
  const client = useApi()
  const auth = useAuthStore()
  const qc = useQueryClient()
  const [key, setKey] = useState('')
  const [visible, setVisible] = useState(false)
  const [empty, setEmpty] = useState(false)
  const input = useRef<HTMLInputElement>(null)

  const login = useMutation({
    mutationFn: (apiKey: string) => client.login(apiKey),
    onSuccess: () => {
      auth.set('in')
      void qc.invalidateQueries()
    },
    onError: () => {
      input.current?.focus()
    },
    onSettled: () => {
      setKey('')
      setVisible(false)
    },
  })

  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (login.isPending) {
      return
    }
    if (key.trim() === '') {
      setEmpty(true)
      return
    }
    login.mutate(key)
  }

  const error = empty ? 'Enter the API key.' : login.isError ? loginError(login.error) : undefined
  // Only a wrong key marks the field; an unreachable daemon is not its fault.
  const wrongKey = login.error instanceof ApiError && login.error.status === 401

  return (
    <SoloLayout>
      <SoloHeading title="Log in">This browser has no session yet, or it ended.</SoloHeading>
      <form onSubmit={submit} noValidate className="grid max-w-[480px] gap-5">
        <Field
          label="API key"
          error={error}
          hint={
            <>
              It is in the file <code className={code}>api_key</code> in Downstream's data folder,
              or <code className={code}>api_key</code> in <code className={code}>config.yaml</code>.
            </>
          }
        >
          {({ id, describedBy }) => (
            <div className="relative">
              <Input
                ref={input}
                id={id}
                type={visible ? 'text' : 'password'}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                autoFocus
                value={key}
                aria-describedby={describedBy}
                aria-invalid={wrongKey || undefined}
                className="pr-11"
                onChange={(e) => {
                  setKey(e.target.value)
                  setEmpty(false)
                }}
              />
              <button
                type="button"
                aria-label="Show API key"
                aria-pressed={visible}
                onClick={() => {
                  setVisible(!visible)
                }}
                className="absolute top-1 right-1 inline-flex size-8 items-center justify-center rounded-control text-mute transition-colors hover:text-ink pointer-coarse:top-0 pointer-coarse:right-0 pointer-coarse:size-10"
              >
                <EyeIcon />
              </button>
            </div>
          )}
        </Field>
        {/* The field's error line is not a live region; this says it once. */}
        <p role="alert" className="sr-only">
          {error}
        </p>
        <div className="mt-1">
          <Button type="submit" variant="primary" loading={login.isPending}>
            {login.isPending ? 'Logging in' : 'Log in'}
          </Button>
        </div>
      </form>
    </SoloLayout>
  )
}

// The eye of the prototype's show-key button; the label and aria-pressed say
// which way it toggles.
function EyeIcon() {
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z" />
      <circle cx="12" cy="12" r="2.5" />
    </svg>
  )
}
