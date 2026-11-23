import { useHealth } from '../api/health'

export function HealthIndicator() {
  const { data, isPending, isError } = useHealth()

  let label = 'Connecting…'
  let dot = 'bg-zinc-400'
  if (isError) {
    label = 'Daemon unreachable'
    dot = 'bg-red-500'
  } else if (!isPending && data.status === 'ok') {
    label = 'Connected'
    dot = 'bg-emerald-500'
  }

  return (
    <span className="flex items-center gap-2 text-xs text-zinc-500 dark:text-zinc-400">
      <span className={`size-2 rounded-full ${dot}`} aria-hidden="true" />
      {label}
    </span>
  )
}
