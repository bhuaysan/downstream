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
  /** Block size in decimal GB; empty or 0 means no block. */
  quota: string
  /** Amount of the block used, in decimal GB. */
  quotaUsed: string
}

export type ServerField =
  'name' | 'host' | 'port' | 'connections' | 'priority' | 'quota' | 'quotaUsed'

// Blocks are sold in decimal units (docs/api.md, Settings: block accounts).
const GB = 1_000_000_000
// Far above any block sold, and well inside a safe integer in bytes.
const maxGB = 1_000_000

/** Bytes as a GB value for a field: up to two decimals, no trailing zeros. */
export function gbText(bytes: number): string {
  return String(Math.round((bytes / GB) * 100) / 100)
}

/**
 * A GB field as bytes: a decimal point or comma, an optional "GB" or "TB"
 * after the number (as copied from a provider's page); empty is 0, else NaN.
 */
export function gbBytes(text: string): number {
  const t = text.trim().replace(',', '.')
  if (t === '') {
    return 0
  }
  const m = /^(\d+(?:\.\d+)?)\s*(gb|tb)?$/i.exec(t)
  if (m === null) {
    return NaN
  }
  const gb = Number(m[1]) * (m[2]?.toLowerCase() === 'tb' ? 1000 : 1)
  return gb > maxGB ? NaN : Math.round(gb * GB)
}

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
    quota: '',
    quotaUsed: '',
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
    quota: s.quotaBytes > 0 ? gbText(s.quotaBytes) : '',
    quotaUsed: s.quotaBytes > 0 ? gbText(s.quotaUsedBytes) : '',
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
  } else if (/[\s/]/.test(host) || /^[^:]+:\d*$/.test(host)) {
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
  if (Number.isNaN(gbBytes(d.quota))) {
    errors.quota = 'Enter the block size in GB or TB, like 500 or 1.5 TB.'
  }
  if (gbBytes(d.quota) > 0 && Number.isNaN(gbBytes(d.quotaUsed))) {
    errors.quotaUsed = 'Enter the amount used in GB or TB, like 120.5.'
  }
  return errors
}

/**
 * The password is left out when empty, which keeps the stored one. With
 * `saved`, the draft the editor opened with, a block size or used amount the
 * user did not change is left out too: the fields show rounded GB, and the
 * daemon keeps counting while the editor is open, so sending them back would
 * overwrite the exact count.
 */
export function serverInput(d: ServerDraft, saved?: ServerDraft): ServerInput {
  const quotaBytes = gbBytes(d.quota)
  // Without a block nothing is counted against one, so a block set later
  // starts at what the owner enters.
  const quotaUsedBytes = quotaBytes > 0 ? gbBytes(d.quotaUsed) : 0
  const quotaChanged = saved === undefined || d.quota.trim() !== saved.quota.trim()
  // A block added to a server that had none needs its used amount, even
  // when the field was left empty (0).
  const usedChanged =
    saved === undefined ||
    d.quotaUsed.trim() !== saved.quotaUsed.trim() ||
    (quotaBytes > 0 && gbBytes(saved.quota) === 0)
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
    ...(quotaChanged && { quotaBytes }),
    ...(usedChanged && { quotaUsedBytes }),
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
  return JSON.stringify([
    d.host.trim(),
    d.port,
    d.tls,
    d.username.trim(),
    d.password,
    d.connections.trim(),
  ])
}

/** True when the test passed but fewer connections opened than configured. */
export function isPartial(result: ServerTestResult, configured: number): boolean {
  return result.ok && result.connections !== null && result.connections < configured
}
