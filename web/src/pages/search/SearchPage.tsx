import { useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState, type JSX } from 'react'

import { ApiError } from '../../api/client'
import { useGrab, useRetryIndexer, useStartSearch } from '../../api/mutations'
import { useCategories, useIndexers, useSearch } from '../../api/queries'
import type { IndexerSearchStatus, SearchResult, SearchSort } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { Button } from '../../components/ui/Button'
import { Dialog } from '../../components/ui/Dialog'
import { Select } from '../../components/ui/Field'
import { useToast } from '../../components/ui/toastContext'
import { focusQueryInput } from '../../lib/focusQuery'
import { FacetPanel } from './FacetPanel'
import { IndexerStrip } from './IndexerStrip'
import { QueryBar } from './QueryBar'
import { toggleOperator } from './queryText'
import { ResultsTable, type GrabOptions } from './ResultsTable'
import {
  AllFailed,
  FailedIndexers,
  NoIndexer,
  NoResults,
  ResultsSkeleton,
  SearchExpired,
  SearchIdle,
} from './SearchStates'
import { SyntaxHelp } from './SyntaxHelp'
import { useStableResults } from './useStableResults'

/** A 404 on a search: the daemon no longer knows it ("Run it again."). */
function isExpired(err: unknown): err is ApiError {
  return err instanceof ApiError && err.status === 404
}

const sortLabels: Record<SearchSort, string> = {
  relevance: 'Best match',
  age: 'Newest',
  size: 'Largest',
  grabs: 'Most grabbed',
}

export function SearchPage({ q, sort }: { q: string; sort: SearchSort }): JSX.Element {
  const navigate = useNavigate()
  const toast = useToast()

  const indexers = useIndexers()
  const categories = useCategories()
  const start = useStartSearch()
  const retryIndexer = useRetryIndexer()
  const grab = useGrab()

  const [draft, setDraft] = useState(q)
  const [lastQ, setLastQ] = useState(q)
  if (q !== lastQ) {
    setLastQ(q)
    setDraft(q)
  }

  const [helpOpen, setHelpOpen] = useState(false)
  const [filtersOpen, setFiltersOpen] = useState(false)
  const [focusedId, setFocusedId] = useState<string | null>(null)
  const [expandedId, setExpandedId] = useState<string | null>(null)
  const [menuFor, setMenuFor] = useState<string | null>(null)
  const [grabbing, setGrabbing] = useState<ReadonlySet<string>>(new Set())
  const resultsRef = useRef<HTMLDivElement>(null)

  // Opening the app (or clearing the query) puts the cursor in the field.
  useEffect(() => {
    if (!q) {
      focusQueryInput()
    }
  }, [q])

  const { mutate: startSearch } = start
  useEffect(() => {
    if (q) {
      startSearch({ query: q, sort })
    }
  }, [q, sort, startSearch])

  const searchId = q ? (start.data?.id ?? null) : null
  const search = useSearch(searchId)
  // On an error TanStack Query keeps the last snapshot, so it stays shown.
  const snapshot = search.data
  // A grab or an indexer retry can also find the search expired (404).
  const [actionExpired, setActionExpired] = useState<{ id: string; message: string } | null>(null)
  const expiredMessage = isExpired(search.error)
    ? search.error.message
    : actionExpired !== null && actionExpired.id === searchId
      ? actionExpired.message
      : null
  const { shown, pending, showAll } = useStableResults(snapshot)
  // Until the first snapshot arrives, every enabled indexer is searching.
  const waiting: IndexerSearchStatus[] = (indexers.data ?? [])
    .filter((ix) => ix.enabled)
    .map((ix) => ({
      indexerId: ix.id,
      indexerName: ix.name,
      state: 'searching',
      resultCount: 0,
      error: null,
      durationMs: null,
    }))

  const [lastSearchId, setLastSearchId] = useState(searchId)
  if (searchId !== lastSearchId) {
    setLastSearchId(searchId)
    setFocusedId(null)
    setExpandedId(null)
  }

  const go = (nextQ: string, nextSort: SearchSort = sort) => {
    void navigate({
      to: '/',
      search: {
        q: nextQ.trim() || undefined,
        sort: nextSort === 'relevance' ? undefined : nextSort,
      },
    })
  }
  const submit = () => {
    if (draft.trim() === q && q) {
      startSearch({ query: q, sort })
    } else {
      go(draft)
    }
  }

  // A toast outlives the page state it was made for; its "Run it again"
  // compares against the current URL, not the one it closed over.
  const current = useRef({ q, sort })
  useEffect(() => {
    current.current = { q, sort }
  }, [q, sort])
  const runAgain = (query: string, querySort: SearchSort) => {
    if (current.current.q === query && current.current.sort === querySort) {
      startSearch({ query, sort: querySort })
    } else {
      go(query, querySort)
    }
  }

  const doGrab = (result: SearchResult, opts: GrabOptions = {}) => {
    setGrabbing((s) => new Set(s).add(result.id))
    const grabSearchId = searchId
    grab.mutate(
      { resultId: result.id, ...opts },
      {
        onSuccess: (job) => {
          toast.show({
            tone: 'success',
            title: `Queued ${result.title}`,
            detail: opts.paused ? `Paused, in ${job.category}` : `In ${job.category}`,
            action: { label: 'Show in queue', onClick: () => void navigate({ to: '/queue' }) },
          })
        },
        onError: (err) => {
          // 400, 502 and 503 carry a plain message to show as is; 404 means
          // the search expired and offers to run it again.
          const searchQ = q
          const searchSort = sort
          if (isExpired(err) && grabSearchId !== null) {
            setActionExpired({ id: grabSearchId, message: err.message })
          }
          toast.show({
            tone: 'error',
            title: `Could not grab ${result.title}`,
            detail: err.message,
            ...(isExpired(err) && {
              action: {
                label: 'Run it again',
                onClick: () => {
                  runAgain(searchQ, searchSort)
                },
              },
            }),
          })
        },
        onSettled: () => {
          setGrabbing((s) => {
            const next = new Set(s)
            next.delete(result.id)
            return next
          })
        },
      },
    )
  }

  const offline = useConnection() === 'offline'
  const retry = (indexerId: string) => {
    if (!snapshot || offline) {
      return
    }
    const id = snapshot.id
    retryIndexer.mutate(
      { searchId: id, indexerId },
      {
        onError: (err) => {
          if (isExpired(err)) {
            setActionExpired({ id, message: err.message })
            return
          }
          toast.show({ tone: 'error', title: 'Could not retry the indexer', detail: err.message })
        },
      },
    )
  }

  const enabledIndexers = (indexers.data ?? []).filter((i) => i.enabled)
  const failed =
    snapshot?.indexers.filter((i) => i.state === 'failed' || i.state === 'timeout') ?? []
  const allFailed =
    snapshot !== undefined &&
    !snapshot.running &&
    failed.length > 0 &&
    failed.length === snapshot.indexers.length
  const facets = snapshot?.facets ?? []

  return (
    <div className="flex flex-col gap-4 px-4 pt-5 pb-(--shell-bottom) md:px-6">
      <h1 className="sr-only">Search</h1>
      <QueryBar
        value={draft}
        onChange={setDraft}
        onSubmit={submit}
        onLeave={() => resultsRef.current?.focus()}
        problems={draft === snapshot?.query ? snapshot.problems : []}
        onHelp={() => {
          setHelpOpen(true)
        }}
      />
      {snapshot && draft === snapshot.query && snapshot.problems.length > 0 && (
        <ul id="query-problems" className="-mt-2 flex flex-col gap-0.5 px-1 text-label text-fail">
          {snapshot.problems.map((p) => (
            <li key={`${String(p.start)}-${String(p.end)}`}>
              <code>{snapshot.query.slice(p.start, p.end)}</code>: {p.message}
            </li>
          ))}
        </ul>
      )}

      {indexers.isSuccess && enabledIndexers.length === 0 ? (
        <NoIndexer />
      ) : !q ? (
        <SearchIdle
          onRun={go}
          onHelp={() => {
            setHelpOpen(true)
          }}
        />
      ) : start.isError ? (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 rounded-surface border border-fail/40 bg-fail/10 px-4 py-3 text-small"
        >
          The search could not start: {start.error.message}
          <Button size="sm" icon="retry" onClick={submit}>
            Try again
          </Button>
        </div>
      ) : (
        <>
          {(snapshot || waiting.length > 0) && (
            <IndexerStrip
              indexers={snapshot?.indexers ?? waiting}
              shown={shown.length}
              total={snapshot?.results.length ?? 0}
              onRetry={retry}
              disabled={offline}
            />
          )}
          {expiredMessage !== null && (
            <SearchExpired
              message={expiredMessage}
              kept={snapshot !== undefined}
              onRun={() => {
                startSearch({ query: q, sort })
              }}
            />
          )}
          {!snapshot ? (
            expiredMessage === null && <ResultsSkeleton />
          ) : snapshot.running && shown.length === 0 ? (
            <ResultsSkeleton />
          ) : allFailed ? (
            <AllFailed indexers={failed} onRetryAll={submit} />
          ) : !snapshot.running && snapshot.results.length === 0 ? (
            <div className="flex flex-col gap-3">
              {failed.length > 0 && (
                <FailedIndexers indexers={failed} answered={0} onRetry={retry} disabled={offline} />
              )}
              <NoResults
                query={q}
                onRemove={(f) => {
                  go(toggleOperator(q, f))
                }}
              />
            </div>
          ) : (
            <div className="grid gap-6 lg:grid-cols-[200px_minmax(0,1fr)]">
              <aside className="hidden lg:block">
                <FacetPanel
                  facets={facets}
                  query={q}
                  onToggle={(op) => {
                    go(toggleOperator(q, op))
                  }}
                />
              </aside>
              <section className="flex min-w-0 flex-col gap-3">
                {failed.length > 0 && (
                  <FailedIndexers
                    indexers={failed}
                    answered={snapshot.indexers.filter((ix) => ix.state === 'done').length}
                    onRetry={retry}
                    disabled={offline}
                  />
                )}
                <div className="flex items-center justify-between gap-3">
                  <Button
                    size="sm"
                    icon="chevronDown"
                    className="lg:hidden"
                    onClick={() => {
                      setFiltersOpen(true)
                    }}
                  >
                    Filters
                  </Button>
                  <label className="ml-auto flex items-center gap-2 text-label text-mute">
                    Sort
                    <Select
                      value={sort}
                      onChange={(e) => {
                        go(q, e.target.value as SearchSort)
                      }}
                      className="h-7 w-36 text-small"
                    >
                      {Object.entries(sortLabels).map(([value, label]) => (
                        <option key={value} value={value}>
                          {label}
                        </option>
                      ))}
                    </Select>
                  </label>
                </div>
                <ResultsTable
                  results={shown}
                  indexerCount={snapshot.indexers.length}
                  focusedId={focusedId}
                  onFocus={setFocusedId}
                  expandedId={expandedId}
                  onExpand={setExpandedId}
                  menuFor={menuFor}
                  onMenu={setMenuFor}
                  categories={categories.data ?? []}
                  grabbing={grabbing}
                  onGrab={doGrab}
                  containerRef={resultsRef}
                />
                {pending > 0 && (
                  <button
                    type="button"
                    onClick={showAll}
                    className="self-center rounded-control border border-hair px-3 py-1 text-small text-ink hover:bg-rise"
                  >
                    {pending} more {pending === 1 ? 'result' : 'results'} arrived. Show them
                  </button>
                )}
              </section>
            </div>
          )}
        </>
      )}

      <SyntaxHelp
        open={helpOpen}
        onClose={() => {
          setHelpOpen(false)
        }}
        onInsert={(text) => {
          setDraft((d: string) => (d.trim() ? `${d.trim()} ${text}` : text))
        }}
      />
      <Dialog
        variant="drawer"
        open={filtersOpen}
        onClose={() => {
          setFiltersOpen(false)
        }}
        title="Filters"
      >
        <FacetPanel
          facets={facets}
          query={q}
          onToggle={(op) => {
            go(toggleOperator(q, op))
          }}
        />
      </Dialog>
    </div>
  )
}
