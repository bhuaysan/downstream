import type { ComponentProps } from 'react'

import { Input } from './ui/Field'
import { Icon } from './ui/Icon'

interface Props extends Omit<ComponentProps<'input'>, 'type'> {
  visible: boolean
  onToggle: () => void
  /** What the toggle reveals, for example "API key" gives "Show API key". */
  what: string
}

// A password-style input with a show/hide toggle. The value is held by the
// caller, who clears it as soon as the request has answered.
export function SecretInput({ visible, onToggle, what, className, ...rest }: Props) {
  return (
    <div className="relative">
      <Input
        {...rest}
        type={visible ? 'text' : 'password'}
        className={`pr-11 ${className ?? ''}`}
      />
      <button
        type="button"
        aria-label={`Show ${what}`}
        aria-pressed={visible}
        onClick={onToggle}
        className="absolute top-1 right-1 inline-flex size-8 items-center justify-center rounded-control text-mute transition-colors hover:text-ink pointer-coarse:top-0 pointer-coarse:right-0 pointer-coarse:size-10"
      >
        <Icon name="eye" />
      </button>
    </div>
  )
}
