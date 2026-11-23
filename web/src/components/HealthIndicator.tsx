import { useHealth } from '../api/health'

export function HealthIndicator() {
  const { data, isPending, isError } = useHealth()

  let label = 'Connecting…'
  let dot = 'bg-subtle'
  if (isError) {
    label = 'Daemon unreachable'
    dot = 'bg-danger'
  } else if (!isPending && data.status === 'ok') {
    label = 'Connected'
    dot = 'bg-accent'
  }

  return (
    <span className="flex items-center gap-2 text-xs text-muted">
      <span className={`size-2 rounded-full ${dot}`} aria-hidden="true" />
      {label}
    </span>
  )
}
