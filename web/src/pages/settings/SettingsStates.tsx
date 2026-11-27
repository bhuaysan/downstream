import type { ReactNode } from 'react'

import { Button } from '../../components/ui/Button'
import { Icon } from '../../components/ui/Icon'
import { Skeleton } from '../../components/ui/Skeleton'

export function SectionHeader(props: { title: string; description: string; actions?: ReactNode }) {
  return (
    <header className="flex flex-wrap items-start justify-between gap-3">
      <div className="flex max-w-[60ch] flex-col gap-1">
        <h2 className="text-title font-medium">{props.title}</h2>
        <p className="text-small text-mute">{props.description}</p>
      </div>
      {props.actions}
    </header>
  )
}

export function SectionSkeleton({ label }: { label: string }) {
  return (
    <div
      className="flex flex-col gap-3 rounded-surface border border-hair p-3"
      aria-busy="true"
      aria-label={`Loading ${label}`}
    >
      {Array.from({ length: 4 }, (_, i) => (
        <div key={i} className="flex items-center gap-4">
          <Skeleton className="h-3.5 flex-1" />
          <Skeleton className="hidden h-3.5 w-24 sm:block" />
          <Skeleton className="hidden h-3.5 w-16 md:block" />
        </div>
      ))}
    </div>
  )
}

export function SectionError(props: { what: string; message: string; onRetry: () => void }) {
  return (
    <div
      role="alert"
      className="flex flex-wrap items-center gap-3 rounded-surface border border-fail/40 bg-fail/10 px-4 py-3 text-small"
    >
      <Icon name="alert" size={14} className="text-fail" />
      The {props.what} could not be loaded: {props.message}
      <Button size="sm" icon="retry" onClick={props.onRetry}>
        Try again
      </Button>
    </div>
  )
}

/** A server-side failure of a save, shown at the top of the form. */
export function FormError({ message }: { message: string | null }) {
  if (message === null) {
    return null
  }
  return (
    <div
      role="alert"
      className="flex items-start gap-2 rounded-surface border border-fail/40 bg-fail/10 px-3 py-2.5 text-small"
    >
      <Icon name="alert" size={14} className="mt-0.5 shrink-0 text-fail" />
      <span>Could not save: {message}</span>
    </div>
  )
}
