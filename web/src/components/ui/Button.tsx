import type { ButtonHTMLAttributes, ReactNode, Ref } from 'react'

import { cn } from '../../lib/cn'
import { buttonClasses, type Size, type Variant } from './buttonClasses'
import { Icon, type IconName } from './Icon'
import { Kbd } from './Kbd'

interface Props extends ButtonHTMLAttributes<HTMLButtonElement> {
  /** React 19 passes ref as a prop; it lands on the <button>. */
  ref?: Ref<HTMLButtonElement>
  variant?: Variant
  size?: Size
  icon?: IconName
  /** Keyboard shortcut shown as a keycap after the label. */
  shortcut?: string
  loading?: boolean
  children?: ReactNode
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
      className={buttonClasses(variant, size, className)}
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
