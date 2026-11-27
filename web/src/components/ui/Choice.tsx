import type { InputHTMLAttributes, ReactNode } from 'react'

import { cn } from '../../lib/cn'

interface Props extends Omit<InputHTMLAttributes<HTMLInputElement>, 'type'> {
  label: ReactNode
  /** Shown at the end of the row, for example a result count in a filter group. */
  count?: ReactNode
}

// A checkbox or radio row: native input, label and an optional count.
// The row is the hit area; it keeps 26 px on desktop and 44 px on touch.
function ChoiceRow({ type, label, count, className, disabled, ...rest }: Props & { type: string }) {
  return (
    <label
      className={cn(
        'flex min-h-[26px] items-center gap-2.5 text-ink-2 pointer-coarse:min-h-11',
        disabled ? 'cursor-default text-mute' : 'cursor-pointer',
        className,
      )}
    >
      <input type={type} disabled={disabled} className="size-[15px] shrink-0" {...rest} />
      <span className="min-w-0 flex-1">{label}</span>
      {count !== undefined && <span className="text-small text-mute">{count}</span>}
    </label>
  )
}

export function Checkbox(props: Props) {
  return <ChoiceRow type="checkbox" {...props} />
}

export function Radio(props: Props) {
  return <ChoiceRow type="radio" {...props} />
}
