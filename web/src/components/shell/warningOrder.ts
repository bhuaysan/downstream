import type { StatusWarning, WarningKind } from '../../api/types'

// Most severe first. The run bar shows the first `warningsInRunBar`; the
// Queue page lists the rest.
const order: WarningKind[] = [
  'disk-full',
  'server-login-failed',
  'server-unreachable',
  'no-server',
  'server-quota-used-up',
  'disk-low',
  'server-quota-low',
  'job-paused',
]

export const warningsInRunBar = 2

/** The warnings, most severe first. */
export function sortWarnings(warnings: readonly StatusWarning[]): StatusWarning[] {
  return [...warnings].sort((a, b) => order.indexOf(a.kind) - order.indexOf(b.kind))
}
