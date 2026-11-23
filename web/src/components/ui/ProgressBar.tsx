import { cn } from '../../lib/cn'

type Tone = 'info' | 'warn' | 'ok' | 'danger' | 'muted'

const fills: Record<Tone, string> = {
  info: 'bg-info',
  warn: 'bg-warn',
  ok: 'bg-ok',
  danger: 'bg-danger',
  muted: 'bg-muted',
}

interface Props {
  /** 0 to 1. Omit for an indeterminate bar. */
  value?: number
  tone?: Tone
  label: string
  className?: string
}

export function ProgressBar({ value, tone = 'info', label, className }: Props) {
  const pct = value === undefined ? undefined : Math.round(Math.min(Math.max(value, 0), 1) * 100)
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={pct}
      className={cn('h-1.5 w-full overflow-hidden rounded-full bg-raised', className)}
    >
      {pct === undefined ? (
        <div className={cn('h-full w-1/3 animate-pulse rounded-full', fills[tone])} />
      ) : (
        <div
          className={cn('h-full rounded-full transition-[width] duration-500', fills[tone])}
          style={{ width: `${String(pct)}%` }}
        />
      )}
    </div>
  )
}
