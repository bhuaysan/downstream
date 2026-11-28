import { useState, type ComponentProps } from 'react'

import { Input } from './ui/Field'
import { Icon } from './ui/Icon'

interface Props extends Omit<ComponentProps<'input'>, 'type'> {
  /** Controlled mode: the parent owns visibility (to hide it again after a request). */
  visible?: boolean
  onToggle?: () => void
  /** What the toggle reveals, for example "API key" gives "Show API key". */
  what?: string
}

// A password-style input with an eye button that shows what was typed. The
// value is held by the caller. Without `visible` the field keeps its own
// state; the button then appears once there is something to show.
export function SecretInput({
  visible,
  onToggle,
  what = 'what you typed',
  className,
  ...rest
}: Props) {
  const [own, setOwn] = useState(false)
  const controlled = visible !== undefined
  const shown = controlled ? visible : own
  const toggle = () => {
    if (controlled) {
      onToggle?.()
    } else {
      setOwn(!own)
    }
  }
  const hasButton = controlled || rest.value !== ''
  return (
    <div className="relative">
      <Input {...rest} type={shown ? 'text' : 'password'} className={`pr-11 ${className ?? ''}`} />
      {hasButton && (
        <button
          type="button"
          aria-label={`Show ${what}`}
          aria-pressed={shown}
          onClick={toggle}
          className="absolute top-1 right-1 inline-flex size-8 items-center justify-center rounded-control text-mute transition-colors hover:text-ink pointer-coarse:top-0 pointer-coarse:right-0 pointer-coarse:size-10"
        >
          <Icon name={shown ? 'eyeOff' : 'eye'} />
        </button>
      )}
    </div>
  )
}
