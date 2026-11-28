import type { ReactNode } from 'react'

// The editor grid from the prototype: six columns where the form is wide,
// two where it is narrow (phone). A container query, so the
// same fields fit the settings editor and the first-run form.
export function FieldGrid({ children }: { children: ReactNode }) {
  return (
    <div className="@container">
      <div className="grid grid-cols-2 gap-x-5 gap-y-4 @min-[40rem]:grid-cols-6">{children}</div>
    </div>
  )
}

/** A label for a control that is not a text field (a checkbox row). */
export function GroupLabel({ children }: { children: ReactNode }) {
  return <span className="text-label font-medium text-mute">{children}</span>
}
