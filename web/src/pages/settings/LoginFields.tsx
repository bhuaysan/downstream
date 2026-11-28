import { useState } from 'react'

import { SecretInput } from '../../components/SecretInput'
import { Radio } from '../../components/ui/Choice'
import { Field, Input } from '../../components/ui/Field'
import { Notice } from '../../components/ui/Notice'
import type { LoginDraft, LoginField } from './loginForm'

interface Props {
  draft: LoginDraft
  /** True when a password is stored: leaving the password empty keeps it. */
  hasPassword: boolean
  error: (key: LoginField) => string | undefined
  touch: (key: LoginField) => void
  onChange: (next: LoginDraft) => void
}

/** User name, new password and its repeat; shared by Settings and the first-run setup. */
export function LoginFields({ draft, hasPassword, error, touch, onChange }: Props) {
  const [visible, setVisible] = useState(false)
  const toggle = () => {
    setVisible(!visible)
  }
  return (
    <>
      <Field label="User name" error={error('username')}>
        {(f) => (
          <Input
            id={f.id}
            aria-invalid={f.invalid}
            aria-describedby={f.describedBy}
            value={draft.username}
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            onChange={(e) => {
              onChange({ ...draft, username: e.target.value })
            }}
            onBlur={() => {
              touch('username')
            }}
          />
        )}
      </Field>
      <Field
        label={hasPassword ? 'New password' : 'Password'}
        error={error('password')}
        hint={
          hasPassword
            ? 'Leave empty to keep the current password. At least 8 characters.'
            : 'At least 8 characters.'
        }
      >
        {(f) => (
          <SecretInput
            id={f.id}
            what="password"
            visible={visible}
            onToggle={toggle}
            aria-invalid={f.invalid}
            aria-describedby={f.describedBy}
            value={draft.password}
            autoComplete="new-password"
            onChange={(e) => {
              onChange({ ...draft, password: e.target.value })
            }}
            onBlur={() => {
              touch('password')
            }}
          />
        )}
      </Field>
      <Field label="Repeat the password" error={error('repeat')}>
        {(f) => (
          <SecretInput
            id={f.id}
            what="repeated password"
            visible={visible}
            onToggle={toggle}
            aria-invalid={f.invalid}
            aria-describedby={f.describedBy}
            value={draft.repeat}
            autoComplete="new-password"
            onChange={(e) => {
              onChange({ ...draft, repeat: e.target.value })
            }}
            onBlur={() => {
              touch('repeat')
            }}
          />
        )}
      </Field>
    </>
  )
}

/** "User name and password" or "No login". */
export function LoginModeChoice(props: {
  value: LoginDraft['mode']
  onChange: (mode: LoginDraft['mode']) => void
}) {
  return (
    <fieldset className="flex flex-col gap-1">
      <legend className="mb-1 text-label font-medium text-mute">How to log in</legend>
      <Radio
        name="login-mode"
        label="User name and password"
        checked={props.value === 'password'}
        onChange={() => {
          props.onChange('password')
        }}
      />
      <Radio
        name="login-mode"
        label="No login"
        checked={props.value === 'off'}
        onChange={() => {
          props.onChange('off')
        }}
      />
    </fieldset>
  )
}

/** Shown when "No login" is chosen or active. */
export function NoLoginWarning() {
  return (
    <Notice state="waiting" title="Anyone can use Downstream">
      Without a login, everyone who can reach this address can add, change and delete downloads. Use
      it only on a network you trust.
    </Notice>
  )
}
