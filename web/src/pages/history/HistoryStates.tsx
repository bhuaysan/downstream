import { useNavigate } from '@tanstack/react-router'

import { Button } from '../../components/ui/Button'
import { EmptyState } from '../../components/ui/EmptyState'
import { Icon } from '../../components/ui/Icon'
import { Skeleton } from '../../components/ui/Skeleton'
import { describeFilters, type HistoryFilters } from './historyParams'

export function HistorySkeleton() {
  return (
    <div
      className="flex flex-col gap-3 rounded-lg border border-line p-3"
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

export function HistoryError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <div
      role="alert"
      className="flex flex-wrap items-center gap-3 rounded-lg border border-danger/40 bg-danger/10 px-4 py-3 text-sm"
    >
      <Icon name="alert" size={14} className="text-danger" />
      The history could not be loaded: {message}
      <Button size="sm" icon="retry" onClick={onRetry}>
        Try again
      </Button>
    </div>
  )
}
