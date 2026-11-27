import type { ButtonHTMLAttributes } from 'react'

import { cn } from '../../lib/cn'
import { Icon, type IconName } from './Icon'

interface Props extends ButtonHTMLAttributes<HTMLButtonElement> {
  /** A toggle chip (a status filter); omit for a plain action chip. */
  pressed?: boolean
  /** An icon after the label, for example "close" on "Remove res:2160p". */
  trailingIcon?: IconName
}

// A small choice or action in a row of chips: filters, recent searches,
// removable query operators. A pressed chip leads with a check mark, so it
// does not rely on its fill alone.
export function Chip({
  pressed,
  trailingIcon,
  className,
  children,
  type = 'button',
  ...rest
}: Props) {
  return (
    <button
      type={type}
      aria-pressed={pressed}
      className={cn(
        'inline-flex h-8 items-center gap-2 rounded-control border px-3 text-small transition-colors pointer-coarse:h-11',
        pressed
          ? 'border-transparent bg-rise font-medium text-ink'
          : 'border-hair text-ink-2 hover:bg-rise',
        className,
      )}
      {...rest}
    >
      {pressed && <Icon name="check" size={14} className="-ml-0.5 text-ink" />}
      {children}
      {trailingIcon && <Icon name={trailingIcon} size={14} className="text-mute" />}
    </button>
  )
}
