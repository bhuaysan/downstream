import { percent } from '../../lib/jobState'
import { cn } from '../../lib/cn'
import { ProgressBar } from '../ui/ProgressBar'

interface Props {
  /** 0 to 1. */
  value: number
  /** Running now: the band ends in frost. */
  running: boolean
  label: string
  className?: string
}

// The depth band with its percentage as text next to it: some band steps
// are below 3:1 against the track in Papier (ROADMAP D2, T1 decisions).
export function Band({ value, running, label, className }: Props) {
  return (
    <div className={cn('flex items-center gap-3', className)}>
      <ProgressBar value={value} tone={running ? 'info' : 'muted'} label={label} />
      <span aria-hidden="true" className="w-[4ch] shrink-0 text-right text-label text-mute">
        {percent(value)}
      </span>
    </div>
  )
}
