import { useId, type ComponentProps, type ReactNode, type SelectHTMLAttributes } from 'react'

import { cn } from '../../lib/cn'
import { Icon } from './Icon'
import { StatusDot } from './State'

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

// Label, control, then the error and the hint under it, as in the prototype:
// the hint stays when an error shows, because it often says how to fix it.
// An error carries the failed shape (a square) beside its words, like every
// state. Both lines are wired to the control for screen readers.
export function Field({ label, hint, error, children }: FieldProps) {
  const id = useId()
  const errorId = `${id}-error`
  const hintId = `${id}-hint`
  const describedBy =
    [error ? errorId : '', hint ? hintId : ''].filter((s) => s !== '').join(' ') || undefined
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <label htmlFor={id} className="text-label font-medium text-mute">
        {label}
      </label>
      {children({ id, describedBy, invalid: Boolean(error) })}
      {error && (
        <p id={errorId} className="flex items-start gap-2 text-small text-fail">
          <StatusDot state="failed" className="mt-[5px]" />
          <span className="min-w-0">{error}</span>
        </p>
      )}
      {/* A plain block, so inline parts of a hint (code, links) stay in the text flow. */}
      {hint && (
        <p id={hintId} className="text-small text-mute">
          {hint}
        </p>
      )}
    </div>
  )
}

export function Input({ className, ...rest }: ComponentProps<'input'>) {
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
