import { useId, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes } from 'react'

import { cn } from '../../lib/cn'
import { Icon } from './Icon'

// Fields sit sunken (deep) with an edge that keeps 3:1 against the page and
// raised surfaces. Focus draws the ink ring from the base layer.
const control =
  'h-10 w-full rounded-control border border-edge bg-deep px-3 text-body text-ink transition-colors placeholder:text-mute focus-visible:outline-offset-1 disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-fail'

interface FieldProps {
  label: string
  hint?: ReactNode
  error?: string
  children: (ids: { id: string; describedBy: string | undefined; invalid: boolean }) => ReactNode
}

// Label, control and the hint or error line under it, wired for screen readers.
export function Field({ label, hint, error, children }: FieldProps) {
  const id = useId()
  const noteId = `${id}-note`
  const note = error ?? hint
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <label htmlFor={id} className="text-label font-medium text-mute">
        {label}
      </label>
      {children({ id, describedBy: note ? noteId : undefined, invalid: Boolean(error) })}
      {note && (
        <p
          id={noteId}
          className={cn('flex items-start gap-2 text-small', error ? 'text-fail' : 'text-mute')}
        >
          {error && <Icon name="alert" size={14} className="mt-[3px]" />}
          {note}
        </p>
      )}
    </div>
  )
}

export function Input({ className, ...rest }: InputHTMLAttributes<HTMLInputElement>) {
  return <input className={cn(control, className)} {...rest} />
}

export function Select({ className, children, ...rest }: SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <div className="relative">
      <select className={cn(control, 'appearance-none pr-9', className)} {...rest}>
        {children}
      </select>
      <Icon
        name="chevronDown"
        size={14}
        className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-mute"
      />
    </div>
  )
}
