import { useRef, useState, type SubmitEvent } from 'react'

import { ApiError } from '../../api/client'
import { SecretInput } from '../../components/SecretInput'
import { Button } from '../../components/ui/Button'
import { Field } from '../../components/ui/Field'
import { loginError, useLoginMutation } from './useLoginMutation'

const code = 'rounded-part bg-rise px-1 text-label text-ink'

// The API key form. The key lives only in the controlled input and is
// cleared as soon as the request has answered; it is never stored.
export function KeyForm({ hint }: { hint?: string }) {
  const [key, setKey] = useState('')
  const [visible, setVisible] = useState(false)
  const [empty, setEmpty] = useState(false)
  const input = useRef<HTMLInputElement>(null)

  const login = useLoginMutation({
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
    login.mutate({ apiKey: key })
  }

  const error = empty
    ? 'Enter the API key.'
    : login.isError
      ? loginError(login.error, "That API key doesn't match.")
      : undefined
  // Only a wrong key marks the field; an unreachable daemon is not its fault.
  const wrongKey = login.error instanceof ApiError && login.error.status === 401

  return (
    <form onSubmit={submit} noValidate className="grid max-w-[480px] gap-5">
      <Field
        label="API key"
        error={error}
        hint={
          <>
            It is in the file <code className={code}>api_key</code> in Downstream's data folder, or{' '}
            <code className={code}>api_key</code> in <code className={code}>config.yaml</code>.
            {hint && <> {hint}</>}
          </>
        }
      >
        {({ id, describedBy }) => (
          <SecretInput
            ref={input}
            id={id}
            what="API key"
            visible={visible}
            onToggle={() => {
              setVisible(!visible)
            }}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            autoFocus
            value={key}
            aria-describedby={describedBy}
            aria-invalid={wrongKey || undefined}
            onChange={(e) => {
              setKey(e.target.value)
              setEmpty(false)
            }}
          />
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
  )
}
