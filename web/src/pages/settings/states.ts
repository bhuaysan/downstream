import type { Indexer, Server } from '../../api/types'
import type { StateKind } from '../../components/ui/State'

/** The state word and its shape for a server row. */
export const serverStates: Record<Server['status'], [string, StateKind]> = {
  ok: ['Connected', 'ok'],
  'login-failed': ['Login failed', 'failed'],
  unreachable: ["Can't be reached", 'failed'],
  untested: ['Not tested', 'idle'],
  'quota-used-up': ['Block used up', 'failed'],
  disabled: ['Turned off', 'idle'],
}

/** What a failed server means for downloads and what to check. */
export const serverProblems: Partial<Record<Server['status'], string>> = {
  'login-failed':
    'Downloads use your other servers. Check the username and password, then test again.',
  unreachable: 'Downstream keeps retrying. Check the host, the port and TLS, then test again.',
  'quota-used-up':
    'Downloads use your other servers. Top up the block, then update the amount used below.',
}

export const indexerStates: Record<Indexer['status'], [string, StateKind]> = {
  ok: ['Working', 'ok'],
  'key-rejected': ['Key rejected', 'failed'],
  unreachable: ["Can't be reached", 'failed'],
  untested: ['Not tested', 'idle'],
  disabled: ['Turned off', 'idle'],
}

export const indexerProblems: Partial<Record<Indexer['status'], string>> = {
  'key-rejected': 'Searches skip it. Copy the API key from your indexer account again.',
  unreachable: "Searches skip it until it answers. Check the URL if it doesn't come back.",
}
