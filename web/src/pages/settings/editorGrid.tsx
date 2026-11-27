import { useState, type InputHTMLAttributes, type ReactNode } from 'react'

import { Input } from '../../components/ui/Field'
import { Icon } from '../../components/ui/Icon'

// The editor grid from the prototype: six columns where the form is wide,
// two where it is narrow (phone, first-run steps). A container query, so the
// same fields fit the settings editor and the narrower first-run form.
export function FieldGrid({ children }: { children: ReactNode }) {
  return (
    <div className="@container">
      <div className="grid grid-cols-2 gap-x-5 gap-y-4 @min-[42rem]:grid-cols-6">{children}</div>
    </div>
  )
}

/** A label for a control that is not a text field (a checkbox row). */
export function GroupLabel({ children }: { children: ReactNode }) {
  return <span className="text-label font-medium text-mute">{children}</span>
}

/** A secret field with a button that shows what was typed. */
export function SecretInput(props: Omit<InputHTMLAttributes<HTMLInputElement>, 'type'>) {
  const [shown, setShown] = useState(false)
  const empty = props.value === ''
  return (
    <span className="relative block">
      <Input {...props} type={shown ? 'text' : 'password'} className="pr-11" />
      {!empty && (
        <button
          type="button"
          aria-label="Show what you typed"
          aria-pressed={shown}
          onClick={() => {
            setShown(!shown)
          }}
          className="absolute top-1 right-1 inline-flex size-8 items-center justify-center rounded-control text-mute transition-colors hover:text-ink"
        >
          <Icon name={shown ? 'eyeOff' : 'eye'} />
        </button>
      )}
    </span>
  )
}
