import type { LoginInput, LoginSettings } from '../../api/types'

export interface LoginDraft {
  mode: 'password' | 'off'
  username: string
  password: string
  repeat: string
}

export type LoginField = 'username' | 'password' | 'repeat'

/** The daemon counts bytes (docs/api.md, Login), so the UI does too. */
const bytes = (text: string) => new TextEncoder().encode(text).length

/** The stored login as a draft; the password is write-only, so it starts empty. */
export function storedLoginDraft(s: LoginSettings): LoginDraft {
  return {
    mode: s.mode === 'off' ? 'off' : 'password',
    username: s.username,
    password: '',
    repeat: '',
  }
}

/** The rules of docs/api.md "Login", checked before the request. */
export function validateLogin(d: LoginDraft, s: LoginSettings) {
  const errors: Partial<Record<LoginField, string>> = {}
  if (d.mode === 'off') {
    return errors
  }
  const name = d.username.trim()
  if (name === '') {
    errors.username = 'Enter a user name.'
  } else if (Array.from(name).length > 64) {
    errors.username = 'Use at most 64 characters.'
  }
  const stored = s.mode === 'password'
  if (d.password === '') {
    if (!stored) {
      errors.password = 'Choose a password.'
    }
  } else if (bytes(d.password) < 8) {
    errors.password = 'Use at least 8 characters.'
  } else if (bytes(d.password) > 256) {
    errors.password = 'Use at most 256 characters.'
  }
  if (d.repeat !== d.password) {
    errors.repeat = "The passwords don't match."
  }
  return errors
}

export function loginInput(d: LoginDraft): LoginInput {
  if (d.mode === 'off') {
    return { mode: 'off' }
  }
  // An empty password keeps the stored one.
  return {
    mode: 'password',
    username: d.username.trim(),
    ...(d.password === '' ? {} : { password: d.password }),
  }
}
