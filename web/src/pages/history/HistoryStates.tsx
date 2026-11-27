import { useNavigate } from '@tanstack/react-router'

import { Button } from '../../components/ui/Button'
import { EmptyState } from '../../components/ui/EmptyState'
import { Icon } from '../../components/ui/Icon'
import { Skeleton } from '../../components/ui/Skeleton'
import { describeFilters, type HistoryFilters } from './historyParams'

export function HistorySkeleton() {
  return (
    <div
      className="flex flex-col gap-3 rounded-surface border border-hair p-3"
      aria-busy="true"
      aria-label="Loading the history"
    >
      {Array.from({ length: 8 }, (_, i) => (
        <div key={i} className="flex items-center gap-4">
          <Skeleton className="h-3.5 flex-1" />
          <Skeleton className="hidden h-3.5 w-20 sm:block" />
          <Skeleton className="hidden h-3.5 w-16 sm:block" />
          <Skeleton className="hidden h-3.5 w-10 md:block" />
        </div>
      ))}
    </div>
  )
}

export function HistoryEmpty() {
  const navigate = useNavigate()
  return (
    <EmptyState
      icon="check"
      title="Nothing in History yet"
      actions={
        <Button
          icon="search"
          onClick={() => {
            void navigate({ to: '/' })
          }}
        >
          Go to search
        </Button>
      }
    >
      Finished downloads show up here. Search for something to get started.
    </EmptyState>
  )
}

export function HistoryNoMatches(props: { filters: HistoryFilters; onClear: () => void }) {
  return (
    <EmptyState
      icon="search"
      title="No entries match"
      actions={
        <Button icon="close" onClick={props.onClear}>
          Clear filters
        </Button>
      }
    >
      Nothing in History has {describeFilters(props.filters)}. Clear the filters to see everything.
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
    <div
      role="alert"
      className="flex flex-wrap items-center gap-3 rounded-surface border border-fail/40 bg-fail/10 px-4 py-2.5 text-small"
    >
      <Icon name="alert" size={14} className="shrink-0 text-fail" />
      <p className="min-w-0 flex-1">{message}</p>
      <span className="flex gap-2">
        {onClear && (
          <Button size="sm" icon="close" onClick={onClear}>
            Clear filters
          </Button>
        )}
        <Button size="sm" icon="retry" onClick={onRetry}>
          Try again
        </Button>
      </span>
    </div>
  )
}

/** A later page failed: the loaded entries stay, with a way to try again. */
export function HistoryMoreError(props: {
  message: string
  loading: boolean
  onRetry: () => void
}) {
  const { message, loading, onRetry } = props
  return (
    <div role="alert" className="flex flex-wrap items-center justify-center gap-3 text-small">
      <span className="flex items-center gap-1.5 text-fail">
        <Icon name="alert" size={14} className="shrink-0" />
        Older entries could not be loaded: {message}
      </span>
      <Button size="sm" icon="retry" loading={loading} onClick={onRetry}>
        Try again
      </Button>
    </div>
  )
}
