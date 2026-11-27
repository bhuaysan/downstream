import { cn } from '../../lib/cn'

type Tone = 'info' | 'warn' | 'ok' | 'danger' | 'muted'

interface Props {
  /** 0 to 1. Omit for an indeterminate band. */
  value?: number
  /** "info" means running now: the band ends in frost. Every other tone is not running. */
  tone?: Tone
  label: string
  className?: string
}

// The depth band, Downstream's signature: the done part is drawn as stepped
// depth tints over the hairline track. Running work steps far → mid → frost;
// work that is not running stops at mid, so frost always means "running now".
export function ProgressBar({ value, tone = 'info', label, className }: Props) {
  const running = tone === 'info'
  const pct = value === undefined ? undefined : Math.min(Math.max(value, 0), 1) * 100
  const steps = running ? ['bg-far', 'bg-mid', 'bg-frost'] : ['bg-far', 'bg-mid']
  const width = (pct ?? 33) / steps.length
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={pct === undefined ? undefined : Math.round(pct)}
      className={cn('flex h-2 w-full overflow-hidden rounded-part bg-hair', className)}
    >
      {steps.map((step) => (
        <i
          key={step}
          className={cn(
            'block h-full transition-[width] duration-(--motion-slow)',
            step,
            pct === undefined && 'animate-breathe',
          )}
          style={{ width: `${String(width)}%` }}
        />
      ))}
    </div>
  )
}
