import type { ReactNode } from 'react'

import { Button } from '../../components/ui/Button'
import { Notice } from '../../components/ui/Notice'
import { Skeleton } from '../../components/ui/Skeleton'

/** Title, the one action of the section and a short lead under it. */
export function SectionHead(props: {
  id: string
  title: string
  lead?: ReactNode
  action?: ReactNode
}) {
  return (
    <>
      <div className="mb-1 flex min-h-10 flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <h2 id={props.id} className="text-title font-medium text-ink">
          {props.title}
        </h2>
        {props.action}
      </div>
      {props.lead && <p className="mb-4 max-w-[72ch] text-small text-mute">{props.lead}</p>}
    </>
  )
}

export function SectionSkeleton({ label }: { label: string }) {
  return (
    <div aria-busy="true" aria-label={`Loading ${label}`} className="flex flex-col">
      {Array.from({ length: 3 }, (_, i) => (
        <div key={i} className="flex h-16 items-center gap-6 border-t border-rise">
          <Skeleton className="h-3.5 w-48" />
          <Skeleton className="h-3.5 w-24 max-[759px]:hidden" />
          <Skeleton className="ml-auto h-3.5 w-16" />
        </div>
      ))}
    </div>
  )
}

export function SectionError(props: { what: string; message: string; onRetry: () => void }) {
  return (
    <Notice
      role="alert"
      state="failed"
      title={`Could not load the ${props.what}`}
      actions={
        <Button size="sm" icon="retry" onClick={props.onRetry}>
          Try again
        </Button>
      }
    >
      {props.message}
    </Notice>
  )
}

/** A server-side failure of a save, shown at the top of the form. */
export function FormError({ message }: { message: string | null }) {
  if (message === null) {
    return null
  }
  return (
    <Notice role="alert" state="failed" title="Not saved">
      {message}
    </Notice>
  )
}
