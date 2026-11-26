import { useNavigate } from '@tanstack/react-router'

import { useRecentSearches, useSavedSearches } from '../../api/queries'
import type { IndexerSearchStatus } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { EmptyState } from '../../components/ui/EmptyState'
import { Icon } from '../../components/ui/Icon'
import { Kbd } from '../../components/ui/Kbd'
import { Skeleton } from '../../components/ui/Skeleton'
import { formatAge } from '../../lib/format'
import { activeFilters } from './queryText'

export function NoIndexer() {
  const navigate = useNavigate()
  return (
    <EmptyState
      icon="search"
      title="Search needs an indexer"
      actions={
        <Button
          variant="primary"
          icon="plus"
          onClick={() => {
            void navigate({ to: '/settings' })
          }}
        >
          Add indexer
        </Button>
      }
    >
      Add a Newznab indexer and Downstream searches it, and every other indexer you add, at once.
      You can still add NZB files by hand in the queue.
    </EmptyState>
  )
}

/** Before the first search: recent and saved searches and a syntax hint. */
export function SearchIdle({
  onRun,
  onHelp,
}: {
  onRun: (query: string) => void
  onHelp: () => void
}) {
  const recent = useRecentSearches()
  const saved = useSavedSearches()
  return (
    <div className="grid gap-8 md:grid-cols-2">
      <QueryList
        title="Recent"
        empty="Your last searches show up here."
        loading={recent.isPending}
        items={(recent.data ?? []).map((r) => ({ query: r.query, meta: formatAge(r.at) }))}
        onRun={onRun}
      />
      <QueryList
        title="Saved"
        empty="Nothing saved yet."
        loading={saved.isPending}
        items={(saved.data ?? []).map((s) => ({ query: s.query, meta: s.name }))}
        onRun={onRun}
      />
      <p className="flex flex-wrap items-center gap-1.5 text-sm text-muted md:col-span-2">
        Press <Kbd>/</Kbd> to search. Narrow it down with operators like
        <code className="font-mono text-xs text-warn">res:1080p</code>,
        <code className="font-mono text-xs text-warn">size:&gt;2gb</code> or
        <code className="font-mono text-xs text-danger">-hevc</code>.
        <button
          type="button"
          onClick={onHelp}
          className="text-fg underline decoration-line-strong underline-offset-2 hover:decoration-fg"
        >
          All operators
        </button>
      </p>
    </div>
  )
}

function QueryList(props: {
  title: string
  empty: string
  loading: boolean
  items: { query: string; meta: string }[]
  onRun: (query: string) => void
}) {
  return (
    <section>
      <h2 className="mb-2 text-xs font-medium text-muted">{props.title}</h2>
      {props.loading ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-4 w-1/2" />
        </div>
      ) : props.items.length === 0 ? (
        <p className="text-sm text-subtle">{props.empty}</p>
      ) : (
        <ul className="flex flex-col">
          {props.items.map((item) => (
            <li key={item.query}>
              <button
                type="button"
                onClick={() => {
                  props.onRun(item.query)
                }}
                className="flex w-full items-center justify-between gap-4 rounded-md px-2 py-1.5 text-left hover:bg-raised"
              >
                <span className="truncate font-mono text-sm">{item.query}</span>
                <span className="shrink-0 text-xs text-subtle">{item.meta}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

export function ResultsSkeleton() {
  return (
    <div
      className="flex flex-col gap-3 rounded-lg border border-line p-3"
      aria-busy="true"
      aria-label="Searching"
    >
      {Array.from({ length: 8 }, (_, i) => (
        <div key={i} className="flex items-center gap-4">
          <Skeleton className="h-3.5 flex-1" />
          <Skeleton className="h-3.5 w-20" />
          <Skeleton className="h-3.5 w-12" />
          <Skeleton className="h-7 w-16" />
        </div>
      ))}
    </div>
  )
}

export function NoResults({
  query,
  onRemove,
}: {
  query: string
  onRemove: (filter: string) => void
}) {
  const filters = activeFilters(query)
  return (
    <EmptyState icon="search" title={`No results for ${query}`}>
      {filters.length > 0 ? (
        <>
          <p>These filters may be too narrow. Remove one to search again:</p>
          <span className="mt-3 flex flex-wrap justify-center gap-2">
            {filters.map((f) => (
              <button
                key={f}
                type="button"
                onClick={() => {
                  onRemove(f)
                }}
                className="inline-flex items-center gap-1.5 rounded-sm border border-line-strong px-2 py-0.5 font-mono text-xs text-fg hover:border-danger hover:text-danger"
              >
                {f}
                <Icon name="close" size={10} />
              </button>
            ))}
          </span>
        </>
      ) : (
        <p>Try fewer or different words.</p>
      )}
    </EmptyState>
  )
}

/** Some indexers failed: name each one and why. */
export function FailedIndexers({
  indexers,
  answered,
  onRetry,
  disabled,
}: {
  indexers: IndexerSearchStatus[]
  /** Indexers that did answer, whose results are shown below. */
  answered: number
  onRetry: (id: string) => void
  disabled: boolean
}) {
  return (
    <div
      role="status"
      className="flex flex-col gap-1 rounded-lg border border-danger/40 bg-danger/10 px-4 py-2.5 text-sm"
    >
      {indexers.map((ix) => (
        <p key={ix.indexerId} className="flex flex-wrap items-center gap-x-2">
          <Icon name="alert" size={14} className="shrink-0 text-danger" />
          <span>{ix.error ?? `${ix.indexerName} did not answer.`}</span>
          <button
            type="button"
            disabled={disabled}
            onClick={() => {
              onRetry(ix.indexerId)
            }}
            className="text-fg underline decoration-line-strong underline-offset-2 hover:decoration-fg disabled:opacity-45"
          >
            Try {ix.indexerName} again
          </button>
        </p>
      ))}
      {answered > 0 && (
        <p className="pl-[22px] text-muted">
          Results from the other {answered} {answered === 1 ? 'indexer are' : 'indexers are'} shown.
        </p>
      )}
    </div>
  )
}

export function AllFailed({
  indexers,
  onRetryAll,
}: {
  indexers: IndexerSearchStatus[]
  onRetryAll: () => void
}) {
  return (
    <EmptyState
      icon="alert"
      title="No indexer answered"
      actions={
        <Button icon="retry" onClick={onRetryAll}>
          Try all again
        </Button>
      }
    >
      <ul className="flex flex-col gap-1 text-left">
        {indexers.map((ix) => (
          <li key={ix.indexerId}>
            <span className="text-fg">{ix.indexerName}:</span> {ix.error ?? 'no answer'}
          </li>
        ))}
      </ul>
    </EmptyState>
  )
}

/** The daemon forgot this search; the last snapshot, if any, stays below. */
export function SearchExpired({
  message,
  kept,
  onRun,
}: {
  message: string
  /** Whether the last snapshot is still shown below. */
  kept: boolean
  onRun: () => void
}) {
  return (
    <div
      role="status"
      className="flex flex-wrap items-center gap-3 rounded-lg border border-warn/40 bg-warn/10 px-4 py-2.5 text-sm"
    >
      <Icon name="info" size={14} className="shrink-0 text-warn" />
      <span>
        {message}
        {kept && <span className="text-muted"> What you see below is from before.</span>}
      </span>
      <Button size="sm" icon="retry" onClick={onRun}>
        Run it again
      </Button>
    </div>
  )
}
