// The login rules of docs/api.md "Login" and its error texts, for the mock.

import { ApiError } from '../client'
import type { LoginCredentials, LoginInput, LoginSettings } from '../types'
import type { MockState } from './state'

const msgWrongKey =
  "That API key is not right. It is in the file api_key in Downstream's data folder, or api_key in config.yaml."
const msgWrongPassword = 'That user name or password is not right.'
const msgTooMany = 'Too many failed logins. Wait a minute and try again.'
const msgSetupLoginOff =
  'The first-run setup needs a user name and password. You can switch the login off later in Settings.'

const bytes = (text: string) => new TextEncoder().encode(text).length

/** The rules of a LoginInput; the 400 texts are the daemon's. */
function validate(state: MockState, input: LoginInput, allowKeep: boolean): void {
  // The type allows only these two; the daemon checks the wire value.
  const mode: string = input.mode
  if (mode !== 'password' && mode !== 'off') {
    throw new ApiError(400, 'mode must be "password" or "off".')
  }
  if (input.mode === 'off') {
    return
  }
  const name = (input.username ?? '').trim()
  // eslint-disable-next-line no-control-regex -- the daemon rejects control characters, so does the mock
  if (Array.from(name).length < 1 || Array.from(name).length > 64 || /[\u0000-\u001f\u007f]/.test(name)) {
    throw new ApiError(400, 'The user name must be 1 to 64 characters.')
  }
  const password = input.password ?? ''
  if (password === '') {
    if (allowKeep && state.login.mode === 'password') {
      return
    }
    throw new ApiError(400, 'Choose a password.')
  }
  if (bytes(password) < 8 || bytes(password) > 256) {
    throw new ApiError(400, 'The password must be 8 to 256 characters long.')
  }
}

function store(state: MockState, input: LoginInput): void {
  if (input.mode === 'off') {
    state.login = { mode: 'off', username: '', password: '' }
    return
  }
  const keep = (input.password ?? '') === '' ? state.login.password : (input.password ?? '')
  state.login = { mode: 'password', username: (input.username ?? '').trim(), password: keep }
}

export function checkLogin(state: MockState, credentials: LoginCredentials): void {
  // The wire body carries one kind of credentials; empty strings count as not sent.
  const wire: { apiKey?: string; username?: string; password?: string } = credentials
  const hasKey = (wire.apiKey ?? '') !== ''
  const hasPassword = (wire.username ?? '') !== '' || (wire.password ?? '') !== ''
  if (hasKey === hasPassword) {
    throw new ApiError(400, 'Send a user name and password, or the API key.')
  }
  if ('apiKey' in credentials) {
    if (credentials.apiKey.trim() === '' || credentials.apiKey.trim() === 'wrong') {
      throw new ApiError(401, msgWrongKey)
    }
    return
  }
  if (credentials.password === 'ratelimit') {
    throw new ApiError(429, msgTooMany)
  }
  if (
    state.login.mode !== 'password' ||
    credentials.username !== state.login.username ||
    credentials.password !== state.login.password
  ) {
    throw new ApiError(401, msgWrongPassword)
  }
}

export function setupLogin(state: MockState, input: LoginInput): void {
  if (state.login.mode !== 'setup') {
    throw new ApiError(409, 'Setup is already done. Log in instead.')
  }
  // The type still allows "off" because PUT /api/settings/login takes it.
  if (input.mode === 'off') {
    throw new ApiError(400, msgSetupLoginOff)
  }
  validate(state, input, false)
  store(state, input)
  state.loggedIn = true
}

export function loginSettings(state: MockState): LoginSettings {
  const { mode, username } = state.login
  return { mode: mode === 'setup' ? 'apikey' : mode, username }
}

export function updateLoginSettings(state: MockState, input: LoginInput): LoginSettings {
  validate(state, input, true)
  store(state, input)
  return loginSettings(state)
}
