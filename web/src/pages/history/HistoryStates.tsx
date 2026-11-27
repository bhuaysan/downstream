import { Link } from '@tanstack/react-router'

import { Button } from '../../components/ui/Button'
import { buttonClasses } from '../../components/ui/buttonClasses'
import { EmptyState } from '../../components/ui/EmptyState'
import { Notice } from '../../components/ui/Notice'
import { Skeleton } from '../../components/ui/Skeleton'
import { describeFilters, type HistoryFilters } from './historyParams'

export function HistorySkeleton() {
  return (
    <div aria-busy="true" aria-label="Loading the history" className="flex flex-col">
      {Array.from({ length: 8 }, (_, i) => (
        <div key={i} className="flex h-14 items-center gap-4 border-t border-rise">
          <Skeleton className="h-3.5 flex-1" />
          <Skeleton className="h-3.5 w-20 max-[759px]:hidden" />
          <Skeleton className="h-3.5 w-14 max-[759px]:hidden" />
          <Skeleton className="h-3.5 w-24" />
        </div>
      ))}
    </div>
  )
}

export function HistoryEmpty() {
  return (
    <EmptyState
      title="Finished downloads show up here"
      actions={
        <Link to="/" className={buttonClasses('secondary', 'md')}>
          Go to Search
        </Link>
      }
    >
      Nothing has finished yet.
    </EmptyState>
  )
}

export function HistoryNoMatches(props: { filters: HistoryFilters; onClear: () => void }) {
  return (
    <EmptyState
      title="No entries match"
      actions={<Button onClick={props.onClear}>Show all entries</Button>}
    >
      Nothing in History has {describeFilters(props.filters)}.
    </EmptyState>
  )
}

interface ErrorProps {
  /** The daemon's message, shown as is. */
  message: string
  onRetry: () => void
  /** Set while filters are active: a bad filter will not load on a retry. */
  onClear?: () => void
}

export function HistoryError({ message, onRetry, onClear }: ErrorProps) {
  return (
    <Notice
      role="alert"
      state="failed"
      title="Could not load the history"
      actions={
        <>
          {onClear && (
            <Button size="sm" variant="outline" onClick={onClear}>
              Clear filters
            </Button>
          )}
          <Button size="sm" onClick={onRetry}>
            Try again
          </Button>
        </>
      }
    >
      {message}
    </Notice>
  )
}

/** A later page failed: the loaded entries stay, with a way to try again. */
export function HistoryMoreError(props: {
  message: string
  loading: boolean
  onRetry: () => void
}) {
  return (
    <Notice
      role="alert"
      state="failed"
      title="Older entries could not be loaded"
      actions={
        <Button size="sm" loading={props.loading} onClick={props.onRetry}>
          Try again
        </Button>
      }
    >
      {props.message}
    </Notice>
  )
}
