import { StatusDot } from '../../components/ui/Badge'

type Dot = 'ok' | 'waiting' | 'failed' | 'idle'

const labels = {
  ok: ['OK', 'ok'],
  'login-failed': ['Login failed', 'failed'],
  'key-rejected': ['Key rejected', 'failed'],
  unreachable: ['Unreachable', 'failed'],
  untested: ['Not tested', 'idle'],
  disabled: ['Disabled', 'idle'],
} as const satisfies Record<string, readonly [string, Dot]>

export type SettingsStatus = keyof typeof labels

// A dot plus a word: the label always says the state.
export function StatusCell({ status }: { status: SettingsStatus }) {
  const [label, dot] = labels[status]
  return (
    <span className="inline-flex items-center gap-2">
      <StatusDot state={dot} />
      <span className={status === 'disabled' || status === 'untested' ? 'text-muted' : undefined}>
        {label}
      </span>
    </span>
  )
}
