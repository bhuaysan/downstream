import { useId } from 'react'

import { cn } from '../../lib/cn'

interface Props {
  checked: boolean
  onChange: (checked: boolean) => void
  label: string
  description?: string
  disabled?: boolean
}

// On is ink, not frost: frost only means "running now".
export function Switch({ checked, onChange, label, description, disabled = false }: Props) {
  const id = useId()
  return (
    <div className="flex items-start justify-between gap-6">
      <div className="flex flex-col gap-0.5">
        <label htmlFor={id} className="text-body text-ink">
          {label}
        </label>
        {description && <p className="text-small text-mute">{description}</p>}
      </div>
      <button
        id={id}
        type="button"
        role="switch"
        aria-checked={checked}
        disabled={disabled}
        onClick={() => {
          onChange(!checked)
        }}
        className={cn(
          'relative mt-px inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors disabled:cursor-not-allowed disabled:opacity-50',
          checked ? 'border-ink-2 bg-ink-2' : 'border-edge bg-deep',
        )}
      >
        <span
          className={cn(
            'size-3.5 rounded-full transition-[translate,background-color]',
            checked ? 'translate-x-[18px] bg-page' : 'translate-x-[2px] bg-mute',
          )}
        />
      </button>
    </div>
  )
}
