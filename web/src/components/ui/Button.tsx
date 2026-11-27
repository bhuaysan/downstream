import type { ButtonHTMLAttributes, ReactNode } from 'react'

import { cn } from '../../lib/cn'
import { Icon, type IconName } from './Icon'
import { Kbd } from './Kbd'

type Variant = 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger'
type Size = 'sm' | 'md'

interface Props extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  size?: Size
  icon?: IconName
  /** Keyboard shortcut shown as a keycap after the label. */
  shortcut?: string
  loading?: boolean
  children?: ReactNode
}

// primary: frost, the one main action of a view (Grab, Save, Add).
// secondary: a tonal fill one step above its surface.
// outline: a hairline, for the second action next to a secondary one.
// ghost: no fill until hovered, for icon buttons and quiet actions.
// danger: an outline with the failed colour, for deleting; hover strengthens the edge
// instead of filling, so the word keeps its contrast on raised surfaces.
const variants: Record<Variant, string> = {
  primary:
    'border-transparent bg-frost font-semibold text-on-frost hover:bg-[color-mix(in_srgb,var(--frost)_86%,var(--ink))]',
  secondary: 'border-transparent bg-(--btn) text-ink hover:bg-(--btn-hover)',
  outline: 'border-(--btn-edge) bg-transparent text-ink hover:bg-(--btn)',
  ghost: 'border-transparent bg-transparent text-mute hover:bg-(--btn) hover:text-ink',
  danger: 'border-(--btn-edge) bg-transparent text-fail hover:border-fail',
}

const sizes: Record<Size, string> = {
  sm: 'h-7.5 gap-1.5 px-3 pointer-coarse:h-11',
  md: 'h-9 gap-2 px-3.5 pointer-coarse:h-11',
}

export function Button({
  variant = 'secondary',
  size = 'md',
  icon,
  shortcut,
  loading = false,
  disabled,
  className,
  children,
  type = 'button',
  ...rest
}: Props) {
  return (
    <button
      type={type}
      disabled={disabled ?? loading}
      aria-busy={loading || undefined}
      className={cn(
        'inline-flex shrink-0 items-center justify-center rounded-control border text-small font-medium whitespace-nowrap transition-[background-color,color,opacity] select-none disabled:cursor-not-allowed disabled:opacity-50 aria-busy:opacity-70',
        variants[variant],
        sizes[size],
        className,
      )}
      {...rest}
    >
      {loading ? <Spinner /> : icon && <Icon name={icon} size={size === 'sm' ? 14 : 16} />}
      {children}
      {shortcut && (
        <Kbd
          className={cn(
            '-mr-1 ml-0.5',
            variant === 'primary' && 'border-on-frost/40 text-on-frost',
          )}
        >
          {shortcut}
        </Kbd>
      )}
    </button>
  )
}

function Spinner() {
  return (
    <svg width="14" height="14" viewBox="0 0 16 16" className="animate-spin" aria-hidden="true">
      <circle
        cx="8"
        cy="8"
        r="6"
        fill="none"
        stroke="currentColor"
        strokeOpacity="0.25"
        strokeWidth="2"
      />
      <path
        d="M14 8a6 6 0 0 0-6-6"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
      />
    </svg>
  )
}
