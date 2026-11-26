import { useQueryClient, useMutation } from '@tanstack/react-query'
import { useState, type SubmitEvent } from 'react'

import { ApiError, unreachableMessage } from '../api/client'
import { useAuthStore } from '../api/auth'
import { useApi } from '../api/useApi'
import { ThemeToggle } from '../components/ThemeToggle'
import { Button } from '../components/ui/Button'
import { Field, Input } from '../components/ui/Field'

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

const code = 'rounded-sm bg-raised px-1 font-mono text-2xs text-fg'

// Full-screen login. The key lives only in the controlled input and is
// cleared as soon as the request has answered; it is never stored.
export function LoginPage() {
  const client = useApi()
  const auth = useAuthStore()
  const qc = useQueryClient()
  const [key, setKey] = useState('')

  const login = useMutation({
    mutationFn: (apiKey: string) => client.login(apiKey),
    onSuccess: () => {
      auth.set('in')
      void qc.invalidateQueries()
    },
    onSettled: () => {
      setKey('')
    },
  })

  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (key !== '') {
      login.mutate(key)
    }
  }

  return (
    <div className="min-h-dvh bg-bg text-fg">
      <div className="mx-auto flex w-full max-w-[26rem] flex-col gap-8 px-5 py-8 md:py-14">
        <header className="flex items-center justify-between">
          <div className="font-mono text-[15px] font-medium">
            <span className="text-accent">~/</span>downstream
          </div>
          <ThemeToggle />
        </header>
        <form onSubmit={submit} className="flex flex-col gap-5">
          <h1 className="text-lg font-semibold">Log in</h1>
          <Field
            label="API key"
            error={login.isError ? loginError(login.error) : undefined}
            hint={
              <>
                It is in the file <code className={code}>api_key</code> in Downstream's data folder,
                or <code className={code}>api_key</code> in{' '}
                <code className={code}>config.yaml</code>.
              </>
            }
          >
            {({ id, describedBy, invalid }) => (
              <Input
                id={id}
                mono
                type="password"
                autoComplete="off"
                spellCheck={false}
                autoFocus
                required
                value={key}
                aria-describedby={describedBy}
                aria-invalid={invalid || undefined}
                onChange={(e) => {
                  setKey(e.target.value)
                }}
              />
            )}
          </Field>
          <Button type="submit" variant="primary" loading={login.isPending} className="self-start">
            Log in
          </Button>
        </form>
      </div>
    </div>
  )
}
