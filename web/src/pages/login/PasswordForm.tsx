import { useRef, useState, type SubmitEvent } from 'react'

import { ApiError } from '../../api/client'
import { SecretInput } from '../../components/SecretInput'
import { Button } from '../../components/ui/Button'
import { Field, Input } from '../../components/ui/Field'
import { loginError, useLoginMutation } from './useLoginMutation'

// The user name and password form. The password lives only in the controlled
// input and is cleared as soon as the request has answered.
export function PasswordForm() {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [visible, setVisible] = useState(false)
  const [empty, setEmpty] = useState<'username' | 'password' | null>(null)
  const nameInput = useRef<HTMLInputElement>(null)
  const passwordInput = useRef<HTMLInputElement>(null)

  const login = useLoginMutation({
    onError: () => {
      passwordInput.current?.focus()
    },
    onSettled: () => {
      setPassword('')
      setVisible(false)
    },
  })

  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (login.isPending) {
      return
    }
    if (username.trim() === '') {
      setEmpty('username')
      nameInput.current?.focus()
      return
    }
    if (password === '') {
      setEmpty('password')
      passwordInput.current?.focus()
      return
    }
    login.mutate({ username: username.trim(), password })
  }

  // A wrong pair marks both fields, with the text once under the password.
  const failure = login.isError
    ? loginError(login.error, "That user name or password doesn't match.")
    : undefined
  const wrong = login.error instanceof ApiError && login.error.status === 401
  const nameError = empty === 'username' ? 'Enter the user name.' : undefined
  const passwordError = empty === 'password' ? 'Enter the password.' : failure
  const alert = nameError ?? passwordError

  return (
    <form onSubmit={submit} noValidate className="grid max-w-[480px] gap-5">
      <Field label="User name" error={nameError}>
        {({ id, describedBy }) => (
          <Input
            ref={nameInput}
            id={id}
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            autoFocus
            value={username}
            aria-describedby={describedBy}
            aria-invalid={wrong || nameError !== undefined || undefined}
            onChange={(e) => {
              setUsername(e.target.value)
              setEmpty(null)
            }}
          />
        )}
      </Field>
      <Field label="Password" error={passwordError}>
        {({ id, describedBy }) => (
          <SecretInput
            ref={passwordInput}
            id={id}
            what="password"
            visible={visible}
            onToggle={() => {
              setVisible(!visible)
            }}
            autoComplete="current-password"
            value={password}
            aria-describedby={describedBy}
            aria-invalid={wrong || empty === 'password' || undefined}
            onChange={(e) => {
              setPassword(e.target.value)
              setEmpty(null)
            }}
          />
        )}
      </Field>
      {/* The field's error line is not a live region; this says it once. */}
      <p role="alert" className="sr-only">
        {alert}
      </p>
      <div className="mt-1">
        <Button type="submit" variant="primary" loading={login.isPending}>
          {login.isPending ? 'Logging in' : 'Log in'}
        </Button>
      </div>
    </form>
  )
}
