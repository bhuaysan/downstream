import type { ReactNode } from 'react'

import { State, type StateKind } from './State'

interface Props {
  state: StateKind
  /** The state word, for example "Quill timed out after 15 s". */
  title: string
  children?: ReactNode
  /** Buttons at the end of the line. */
  actions?: ReactNode
  role?: 'status' | 'alert'
}

// An inline notice inside a page: a raised line with the state word first,
// then what it means and what to do. Not a toast, not a banner. It fades
// in where it appears (enter-rise).
export function Notice({ state, title, children, actions, role }: Props) {
  return (
    <div
      role={role}
      className="enter-rise flex min-h-12 surface-rise flex-wrap items-center gap-x-4 gap-y-2 rounded-control px-4 py-2 text-small text-ink-2"
    >
      <State state={state} wrap className="min-w-0 font-medium text-ink">
        {title}
      </State>
      {children && <span>{children}</span>}
      {actions && <span className="ml-auto flex flex-wrap gap-2">{actions}</span>}
    </div>
  )
}
