import { cn } from '../../lib/cn'

type Tone = 'info' | 'warn' | 'ok' | 'danger' | 'muted'

interface Props {
  /** 0 to 1. Omit for an indeterminate band. */
  value?: number
  /**
   * "info" means running now: the band ends in frost. "muted" is waiting
   * work and stops at mid. "ok", "warn" and "danger" end in the state colour
   * (done, wait, fail); none of them is running, so none uses frost.
   */
  tone?: Tone
  label: string
  className?: string
}

// The depth band, Downstream's signature: the done part is drawn as stepped
// depth tints over the hairline track. Running work steps far → mid → frost;
// work that is not running never reaches frost, so frost always means
// "running now". A finished, waiting or failed band ends in its state colour.
const endStep: Record<Tone, string[]> = {
  info: [],
  muted: [],
  ok: ['bg-done'],
  warn: ['bg-wait'],
  danger: ['bg-fail'],
}

export function ProgressBar({ value, tone = 'info', label, className }: Props) {
  const running = tone === 'info'
  const pct = value === undefined ? undefined : Math.min(Math.max(value, 0), 1) * 100
  const steps = running ? ['bg-far', 'bg-mid', 'bg-frost'] : ['bg-far', 'bg-mid', ...endStep[tone]]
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
