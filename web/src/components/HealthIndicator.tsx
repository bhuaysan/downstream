import { useConnection } from '../api/useConnection'

const states = {
  connected: { label: 'Connected', dot: 'bg-accent' },
  reconnecting: { label: 'Reconnecting…', dot: 'bg-subtle' },
  offline: { label: 'Daemon unreachable', dot: 'bg-danger' },
} as const

export function HealthIndicator() {
  const { label, dot } = states[useConnection()]

  return (
    <span className="flex items-center gap-2 text-xs text-muted">
      <span className={`size-2 rounded-full ${dot}`} aria-hidden="true" />
      {label}
    </span>
  )
}
