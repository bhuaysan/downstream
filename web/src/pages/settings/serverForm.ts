import type { Server, ServerInput, ServerTestResult } from '../../api/types'

export interface ServerDraft {
  name: string
  host: string
  port: string
  tls: boolean
  username: string
  password: string
  connections: string
  priority: string
  enabled: boolean
  /** True once the port no longer follows the TLS switch (563 / 119). */
  portTouched: boolean
}

export type ServerField = 'name' | 'host' | 'port' | 'connections' | 'priority'

export const defaultPort = (tls: boolean): number => (tls ? 563 : 119)

export function newServerDraft(nextPriority: number): ServerDraft {
  return {
    name: '',
    host: '',
    port: String(defaultPort(true)),
    tls: true,
    username: '',
    password: '',
    connections: '8',
    priority: String(nextPriority),
    enabled: true,
    portTouched: false,
  }
}

export function draftFromServer(s: Server): ServerDraft {
  return {
    name: s.name,
    host: s.host,
    port: String(s.port),
    tls: s.tls,
    username: s.username,
    password: '',
    connections: String(s.connections),
    priority: String(s.priority),
    enabled: s.enabled,
    portTouched: s.port !== defaultPort(s.tls),
  }
}

/** Switching TLS moves the port along unless the user picked their own. */
export function withTls(draft: ServerDraft, tls: boolean): ServerDraft {
  return draft.portTouched ? { ...draft, tls } : { ...draft, tls, port: String(defaultPort(tls)) }
}

const whole = (text: string): number => (/^\d+$/.test(text.trim()) ? Number(text) : NaN)

export function validateServer(d: ServerDraft): Partial<Record<ServerField, string>> {
  const errors: Partial<Record<ServerField, string>> = {}
  if (d.name.trim() === '') {
    errors.name = 'Give the server a name.'
  }
  const host = d.host.trim()
  if (host === '') {
    errors.host = 'Enter the host name, like news.example.com.'
  } else if (/[\s/:]/.test(host)) {
    errors.host = 'Use the host name only, without https:// or a port.'
  }
  const port = whole(d.port)
  if (!(port >= 1 && port <= 65535)) {
    errors.port = 'Enter a port from 1 to 65535.'
  }
  const connections = whole(d.connections)
  if (!(connections >= 1 && connections <= 100)) {
    errors.connections = 'Enter a number from 1 to 100.'
  }
  if (!(whole(d.priority) >= 0)) {
    errors.priority = 'Enter 0 or higher. Lower numbers are tried first.'
  }
  return errors
}

/** The password is left out when empty, which keeps the stored one. */
export function serverInput(d: ServerDraft): ServerInput {
  return {
    name: d.name.trim(),
    host: d.host.trim(),
    port: Number(d.port),
    tls: d.tls,
    username: d.username.trim(),
    ...(d.password !== '' && { password: d.password }),
    connections: Number(d.connections),
    priority: Number(d.priority),
    enabled: d.enabled,
  }
}

/** Saved servers as input, for changes that must not touch the password. */
export function inputFromServer(s: Server): ServerInput {
  return {
    name: s.name,
    host: s.host,
    port: s.port,
    tls: s.tls,
    username: s.username,
    connections: s.connections,
    priority: s.priority,
    enabled: s.enabled,
  }
}

/** The fields that change what a connection test says. */
export function connectionKey(d: ServerDraft): string {
  return JSON.stringify([d.host.trim(), d.port, d.tls, d.username.trim(), d.password])
}

export function serverTestText(r: ServerTestResult, d: ServerDraft): string {
  switch (r.error) {
    case 'unreachable':
      return `Cannot reach ${d.host.trim()}:${d.port}. Check the host name and the port, and that this machine is online.`
    case 'tls':
      return `The secure connection failed. Check that TLS matches the port: ${String(defaultPort(true))} usually uses TLS, ${String(defaultPort(false))} does not.`
    case 'login-rejected':
      return 'The server rejected the username or password. Check both, and that the account is active.'
    case 'too-many-connections':
      return 'The server accepted the login but allows fewer connections than asked for. Lower Connections and test again.'
    case null:
      return r.message
  }
}
