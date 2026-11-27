import { Link, useNavigate } from '@tanstack/react-router'
import { Fragment } from 'react'

import { useRecentSearches, useSavedSearches } from '../../api/queries'
import type { Indexer, IndexerSearchStatus, QueryProblem } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { buttonClasses } from '../../components/ui/buttonClasses'
import { Chip } from '../../components/ui/Chip'
import { EmptyState } from '../../components/ui/EmptyState'
import { Notice } from '../../components/ui/Notice'
import { Skeleton } from '../../components/ui/Skeleton'
import { State, type StateKind } from '../../components/ui/State'
import { formatAge } from '../../lib/format'
import { StateRow } from './FilterColumn'
import { activeFilters } from './queryText'
import { syntaxListId } from './SyntaxList'

export function NoIndexer() {
  const navigate = useNavigate()
  return (
    <EmptyState
      title="Search needs an indexer"
      actions={
        <Button
          variant="primary"
          icon="plus"
          onClick={() => {
            void navigate({ to: '/settings/$section', params: { section: 'indexers' } })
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

const linkButton =
  'rounded-part text-small text-mute underline decoration-hair underline-offset-3 hover:text-ink hover:decoration-current'

/** Before the first search: a syntax hint, recent and saved searches. */
export function SearchIdle({
  onRun,
  onSyntax,
  syntaxOpen,
}: {
  onRun: (query: string) => void
  onSyntax: () => void
  syntaxOpen: boolean
}) {
  const recent = useRecentSearches()
  const saved = useSavedSearches()
  return (
    <div className="flex flex-col gap-6">
      <p className="text-small text-mute">
        Try <b className="font-medium text-ink">res:1080p</b>,{' '}
        <b className="font-medium text-ink">-hevc</b>,{' '}
        <b className="font-medium text-ink">size:&lt;8gb</b> or{' '}
        <b className="font-medium text-ink">s02e03</b>.{' '}
        <button
          type="button"
          aria-expanded={syntaxOpen}
          aria-controls={syntaxOpen ? syntaxListId : undefined}
          onClick={onSyntax}
          className={linkButton}
        >
          {syntaxOpen ? 'Hide operators' : 'All operators'}
        </button>
      </p>
      <div className="grid grid-cols-2 gap-10 max-[759px]:grid-cols-1 max-[759px]:gap-6">
        <QueryList
          title="Recent searches"
          empty="Your last searches show up here."
          loading={recent.isPending}
          error={recent.isError}
          items={(recent.data ?? []).map((r) => ({ query: r.query, meta: formatAge(r.at) }))}
          onRun={onRun}
        />
        <QueryList
          title="Saved searches"
          empty="Nothing saved yet."
          loading={saved.isPending}
          error={saved.isError}
          items={(saved.data ?? []).map((s) => ({
            query: s.query,
            meta: s.name === s.query ? '' : s.name,
          }))}
          onRun={onRun}
          note="Saving a search from here comes later."
        />
      </div>
    </div>
  )
}

function QueryList(props: {
  title: string
  empty: string
  loading: boolean
  error: boolean
  items: { query: string; meta: string }[]
  onRun: (query: string) => void
  note?: string
}) {
  return (
    <section>
      <h2 className="mb-2 text-title">{props.title}</h2>
      {props.loading ? (
        <div className="flex flex-col gap-3 py-2" aria-busy="true">
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-4 w-1/2" />
        </div>
      ) : props.error ? (
        <p className="text-small text-mute">These could not be loaded.</p>
      ) : props.items.length === 0 ? (
        <p className="text-small text-mute">{props.empty}</p>
      ) : (
        <ul>
          {props.items.map((item) => (
            <li
              key={item.query}
              className="flex min-h-11 items-center gap-4 border-t border-rise first:border-t-0"
            >
              <button
                type="button"
                onClick={() => {
                  props.onRun(item.query)
                }}
                className="min-h-11 min-w-0 flex-1 rounded-part text-left text-body [overflow-wrap:anywhere] text-ink underline decoration-transparent underline-offset-3 hover:decoration-hair"
              >
                {item.query}
              </button>
              {item.meta && <span className="shrink-0 text-small text-mute">{item.meta}</span>}
            </li>
          ))}
        </ul>
      )}
      {props.note && <p className="mt-3 text-small text-mute">{props.note}</p>}
    </section>
  )
}

const readiness: Record<Indexer['status'], [StateKind, string]> = {
  ok: ['ok', 'ready'],
  untested: ['idle', 'not tested'],
  'key-rejected': ['failed', 'key rejected'],
  unreachable: ['failed', 'unreachable'],
  disabled: ['idle', 'off'],
}

/** The side column before a search: which indexers will be asked. */
export function IdleIndexers({ indexers }: { indexers: Indexer[] }) {
  return (
    <div className="flex flex-col">
      <div className="flex min-h-10 items-baseline">
        <h2 className="text-title">Indexers</h2>
      </div>
      <fieldset className="min-w-0">
        <legend className="h-5.5 text-label font-medium text-mute">Ready to search</legend>
        {indexers.map((ix) => {
          const [state, word] = readiness[ix.status]
          return (
            <StateRow key={ix.id} state={state} name={ix.name} fail={state === 'failed'}>
              {word}
            </StateRow>
          )
        })}
      </fieldset>
    </div>
  )
}

export function ResultsSkeleton() {
  return (
    <div className="flex flex-col" aria-busy="true" aria-label="Searching">
      {Array.from({ length: 8 }, (_, i) => (
        <div key={i} className="flex h-14 items-center gap-4 border-t border-rise">
          <Skeleton className="h-3.5 flex-1" />
          <Skeleton className="h-3.5 w-16 max-[759px]:hidden" />
          <Skeleton className="h-3.5 w-12 max-[759px]:hidden" />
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
    <EmptyState
      title={`No results for ${query}`}
      actions={
        filters.length > 0 &&
        filters.map((f) => (
          <Chip
            key={f}
            trailingIcon="close"
            onClick={() => {
              onRemove(f)
            }}
          >
            Remove {f}
          </Chip>
        ))
      }
    >
      {filters.length > 0
        ? 'These parts of the query narrow it down. Remove one to widen the search.'
        : 'No indexer has a release with these words.'}
    </EmptyState>
  )
}

function plain(text: string): string {
  return text.replace(/\.\s*$/, '')
}

function names(list: string[]): string {
  if (list.length <= 1) {
    return list.join('')
  }
  return `${list.slice(0, -1).join(', ')} and ${list.at(-1) ?? ''}`
}

/**
 * One notice per indexer that failed or timed out while others answered,
 * and one for those still searching.
 */
export function IndexerNotices({
  indexers,
  onRetry,
  disabled,
}: {
  indexers: IndexerSearchStatus[]
  onRetry: (id: string) => void
  disabled: boolean
}) {
  const answered = indexers.filter((ix) => ix.state === 'done').length
  const searching = indexers.filter((ix) => ix.state === 'searching')
  const failed = indexers.filter((ix) => ix.state === 'failed' || ix.state === 'timeout')
  const others =
    answered === 0
      ? null
      : `Results from the other ${String(answered)} ${answered === 1 ? 'indexer are' : 'indexers are'} shown.`
  return (
    <>
      {failed.map((ix) => (
        <Notice
          key={ix.indexerId}
          state="failed"
          role="status"
          title={
            ix.state === 'timeout'
              ? plain(ix.error ?? `${ix.indexerName} timed out`)
              : `${ix.indexerName} failed`
          }
          actions={
            <Button
              size="sm"
              disabled={disabled}
              onClick={() => {
                onRetry(ix.indexerId)
              }}
            >
              Retry {ix.indexerName}
            </Button>
          }
        >
          {ix.state === 'failed' && ix.error ? `${ix.error} ` : ''}
          {others}
        </Notice>
      ))}
      {searching.length > 0 && answered + failed.length > 0 && (
        <Notice
          state="running"
          role="status"
          title={`${names(searching.map((ix) => ix.indexerName))} ${searching.length === 1 ? 'is' : 'are'} still searching`}
        >
          {searching.length === 1
            ? 'Its results join below when it answers.'
            : 'Their results join below when they answer.'}
        </Notice>
      )}
    </>
  )
}

export function AllFailed({
  indexers,
  onRetryAll,
}: {
  indexers: IndexerSearchStatus[]
  onRetryAll: () => void
}) {
  const asked =
    indexers.length === 1 ? 'the one indexer' : `all ${String(indexers.length)} indexers`
  return (
    <EmptyState
      title="No indexer could answer"
      actions={
        <>
          <Button onClick={onRetryAll}>Retry all</Button>
          <Link
            to="/settings/$section"
            params={{ section: 'indexers' }}
            className={buttonClasses('outline')}
          >
            Indexer settings
          </Link>
        </>
      }
    >
      <p>Downstream asked {asked}. None of them returned results.</p>
      <ul className="mt-3 flex flex-col">
        {indexers.map((ix) => (
          <li
            key={ix.indexerId}
            className="flex min-h-11 flex-wrap items-center gap-x-4 border-t border-rise text-small first:border-t-0"
          >
            <State state="failed" className="text-body text-ink-2">
              {ix.indexerName}
            </State>
            <span>{ix.error ?? (ix.state === 'timeout' ? 'timed out.' : 'failed.')}</span>
          </li>
        ))}
      </ul>
    </EmptyState>
  )
}

/** The daemon forgot this search; the last snapshot, if any, stays below. */
export function SearchExpired({ kept, onRun }: { kept: boolean; onRun: () => void }) {
  return (
    <Notice
      state="waiting"
      role="status"
      title="This search has expired"
      actions={
        <Button size="sm" onClick={onRun}>
          Run it again
        </Button>
      }
    >
      Downstream keeps a search for 15 minutes.
      {kept && ' What you see below is from before.'}
    </Notice>
  )
}

export const problemsId = 'query-problems'

/** Parts of the query the daemon read as plain text. */
export function QueryProblems({ query, problems }: { query: string; problems: QueryProblem[] }) {
  return (
    <div id={problemsId}>
      <Notice state="waiting" role="status" title="Part of the query could not be used as written">
        {problems.map((p, i) => (
          <Fragment key={`${String(p.start)}-${String(p.end)}-${String(i)}`}>
            {i > 0 && ' '}
            <b className="font-medium text-ink">{query.slice(p.start, p.end)}</b>: {p.message}
          </Fragment>
        ))}
      </Notice>
    </div>
  )
}

export function StartFailed({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <Notice
      state="failed"
      role="alert"
      title="The search could not start"
      actions={
        <Button size="sm" onClick={onRetry}>
          Try again
        </Button>
      }
    >
      {message}
    </Notice>
  )
}
