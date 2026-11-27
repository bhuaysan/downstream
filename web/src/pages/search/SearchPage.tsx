import { useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState, type JSX } from 'react'
import { flushSync } from 'react-dom'

import { ApiError } from '../../api/client'
import { useGrab, useRetryIndexer, useStartSearch } from '../../api/mutations'
import { useCategories, useIndexers, useSearch } from '../../api/queries'
import type { IndexerSearchStatus, SearchResult, SearchSnapshot, SearchSort } from '../../api/types'
import { useConnection } from '../../api/useConnection'
import { useFlight } from '../../components/shell/useFlight'
import { Button } from '../../components/ui/Button'
import { Dialog } from '../../components/ui/Dialog'
import { Select } from '../../components/ui/Field'
import { useToast } from '../../components/ui/toastContext'
import { focusQueryInput } from '../../lib/focusQuery'
import { FilterColumn } from './FilterColumn'
import { QueryBar } from './QueryBar'
import { opnorm, toggleOperator, tokenize } from './queryText'
import { ResultsTable, type GrabOptions } from './ResultsTable'
import {
  AllFailed,
  IdleIndexers,
  IndexerNotices,
  NoIndexer,
  NoResults,
  problemsId,
  QueryProblems,
  ResultsSkeleton,
  SearchExpired,
  SearchIdle,
  StartFailed,
} from './SearchStates'
import { SyntaxList } from './SyntaxList'
import { useStableResults } from './useStableResults'

/** A 404 on a search: the daemon no longer knows it ("Run it again."). */
function isExpired(err: unknown): err is ApiError {
  return err instanceof ApiError && err.status === 404
}

const sortLabels: Record<SearchSort, string> = {
  relevance: 'Best match',
  age: 'Newest first',
  size: 'Largest first',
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

  const [syntaxOpen, setSyntaxOpen] = useState(false)
  const [filtersOpen, setFiltersOpen] = useState(false)
  const [focusedId, setFocusedId] = useState<string | null>(null)
  const [expandedId, setExpandedId] = useState<string | null>(null)
  const [menuFor, setMenuFor] = useState<string | null>(null)
  const [grabbing, setGrabbing] = useState<ReadonlySet<string>>(new Set())
  const [grabbed, setGrabbed] = useState<ReadonlySet<string>>(new Set())
  // Grabbed and still travelling into the run bar: the row's "Queued" waits dimmed.
  const [landing, setLanding] = useState<ReadonlySet<string>>(new Set())
  const fly = useFlight()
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
  // The filter column keeps the last counts while the next search starts,
  // so it does not vanish under the checkbox that was just ticked.
  const [lastSnapshot, setLastSnapshot] = useState<SearchSnapshot | undefined>(snapshot)
  if (snapshot && snapshot !== lastSnapshot) {
    setLastSnapshot(snapshot)
  }
  const facetSource = snapshot ?? (q ? lastSnapshot : undefined)

  // A grab or an indexer retry can also find the search expired (404).
  const [actionExpired, setActionExpired] = useState<string | null>(null)
  const expired = isExpired(search.error) || (actionExpired !== null && actionExpired === searchId)
  const { shown, pending, showAll } = useStableResults(snapshot)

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

  // mutateAsync per call: with mutate, TanStack Query runs the per-call
  // callbacks only for the latest call, so a second grab (or retry) before
  // the first settles would swallow the first one's result.
  const doGrab = (result: SearchResult, opts: GrabOptions = {}) => {
    setGrabbing((s) => new Set(s).add(result.id))
    const grabSearchId = searchId
    // A toast's "Run it again" uses the search the grab was made from.
    const searchQ = q
    const searchSort = sort
    grab
      .mutateAsync({ resultId: result.id, ...opts })
      .then(
        (job) => {
          // The row shows "Queued" first (committed now, so the name has
          // its final wrap), then the name travels into the run bar; the
          // toast follows once it has landed (at once with reduced motion).
          flushSync(() => {
            setGrabbed((s) => new Set(s).add(result.id))
            setLanding((s) => new Set(s).add(result.id))
          })
          const name = document
            .getElementById(`result-${result.id}`)
            ?.querySelector('[data-flight-source]')
          const flight = fly(name ?? null, result.title)
          void flight.then(() => {
            setLanding((s) => {
              const next = new Set(s)
              next.delete(result.id)
              return next
            })
            toast.show({
              tone: 'success',
              title: `Queued ${result.title}`,
              detail: opts.paused ? `Paused, in ${job.category}` : `In ${job.category}`,
              action: { label: 'Show in queue', onClick: () => void navigate({ to: '/queue' }) },
            })
          })
        },
        (err: unknown) => {
          // 400, 502 and 503 carry a plain message to show as is; 404 means
          // the search expired and offers to run it again.
          if (isExpired(err) && grabSearchId !== null) {
            setActionExpired(grabSearchId)
          }
          toast.show({
            tone: 'error',
            title: `Could not grab ${result.title}`,
            detail: err instanceof Error ? err.message : String(err),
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
      )
      .finally(() => {
        setGrabbing((s) => {
          const next = new Set(s)
          next.delete(result.id)
          return next
        })
      })
  }

  const offline = useConnection() === 'offline'
  const retry = (indexerId: string) => {
    if (!snapshot || offline) {
      return
    }
    const id = snapshot.id
    retryIndexer.mutateAsync({ searchId: id, indexerId }).catch((err: unknown) => {
      if (isExpired(err)) {
        setActionExpired(id)
        return
      }
      toast.show({
        tone: 'error',
        title: 'Could not retry the indexer',
        detail: err instanceof Error ? err.message : String(err),
      })
    })
  }

  const enabledIndexers = (indexers.data ?? []).filter((i) => i.enabled)
  // Until the first snapshot arrives, every enabled indexer is searching.
  const statuses: IndexerSearchStatus[] =
    snapshot?.indexers ??
    enabledIndexers.map((ix) => ({
      indexerId: ix.id,
      indexerName: ix.name,
      state: 'searching',
      resultCount: 0,
      error: null,
      durationMs: null,
    }))
  const failed = statuses.filter((i) => i.state === 'failed' || i.state === 'timeout')
  const allFailed =
    snapshot !== undefined &&
    !snapshot.running &&
    failed.length > 0 &&
    failed.length === snapshot.indexers.length
  const answered = statuses.filter((i) => i.state === 'done').length
  const filterCount = tokenize(q).filter((t) => t.kind === 'operator').length
  const noIndexer = indexers.isSuccess && enabledIndexers.length === 0

  const filters = (inSheet: boolean) => (
    <FilterColumn
      query={q}
      facets={facetSource?.facets ?? []}
      indexers={enabledIndexers}
      statuses={snapshot?.indexers}
      onQuery={go}
      title={!inSheet}
    />
  )

  let body: JSX.Element | null
  if (noIndexer) {
    body = <NoIndexer />
  } else if (!q) {
    body = (
      <SearchIdle
        onRun={go}
        syntaxOpen={syntaxOpen}
        onSyntax={() => {
          setSyntaxOpen(!syntaxOpen)
        }}
      />
    )
  } else if (start.isError) {
    body = <StartFailed message={start.error.message} onRetry={submit} />
  } else if (!snapshot) {
    body = expired ? null : <ResultsSkeleton />
  } else if (snapshot.running && shown.length === 0) {
    body = <ResultsSkeleton />
  } else if (allFailed) {
    body = (
      <AllFailed
        indexers={failed}
        onRetryAll={() => {
          failed.forEach((ix) => {
            retry(ix.indexerId)
          })
        }}
      />
    )
  } else if (!snapshot.running && snapshot.results.length === 0) {
    body = (
      <NoResults
        query={q}
        onRemove={(f) => {
          go(toggleOperator(q, f))
        }}
      />
    )
  } else {
    body = (
      <div className="flex flex-col">
        <ResultsTable
          results={shown}
          focusedId={focusedId}
          onFocus={setFocusedId}
          expandedId={expandedId}
          onExpand={setExpandedId}
          menuFor={menuFor}
          onMenu={setMenuFor}
          categories={categories.data ?? []}
          grabbing={grabbing}
          grabbed={grabbed}
          landing={landing}
          onGrab={doGrab}
          containerRef={resultsRef}
        />
        <p className="-mx-3 flex min-h-8 flex-wrap items-center gap-x-4 border-t border-rise px-3 text-small text-mute">
          {pending > 0 ? (
            <>
              {shown.length} shown, {pending} more arrived
              <button
                type="button"
                onClick={showAll}
                className="rounded-part text-ink-2 underline decoration-hair underline-offset-3 hover:text-ink hover:decoration-current"
              >
                Show them
              </button>
            </>
          ) : (
            `All ${String(shown.length)} shown`
          )}
        </p>
      </div>
    )
  }

  const merged = shown.reduce((sum, r) => sum + Math.max(r.sources.length - 1, 0), 0)
  const total = snapshot?.results.length ?? 0
  const showMeta =
    Boolean(q) &&
    snapshot !== undefined &&
    !allFailed &&
    !start.isError &&
    !(snapshot.running && shown.length === 0)
  const problems = snapshot && snapshot.problems.length > 0 ? snapshot.problems : []

  return (
    <div className="grid flex-1 grid-cols-[288px_minmax(0,1fr)] max-[759px]:grid-cols-1">
      <h1 className="sr-only">Search</h1>
      <aside
        aria-label={q ? 'Filters' : 'Indexers'}
        className="sticky top-(--shell-top) max-h-[calc(100dvh-var(--shell-top))] min-h-[calc(100dvh-var(--shell-top))] self-start overflow-y-auto border-r border-hair pt-6 pr-6 pb-(--shell-bottom) pl-8 [scrollbar-width:none] max-[759px]:hidden"
      >
        {noIndexer ? null : q ? filters(false) : <IdleIndexers indexers={enabledIndexers} />}
      </aside>
      <section className="flex min-w-0 flex-col gap-3 px-8 pt-6 pb-(--shell-bottom) max-[759px]:px-4 max-[759px]:pt-4">
        <QueryBar
          value={draft}
          onChange={setDraft}
          onSubmit={submit}
          onLeave={() => resultsRef.current?.focus()}
          problems={draft === snapshot?.query ? snapshot.problems : []}
          describedBy={problems.length > 0 && draft === snapshot?.query ? problemsId : undefined}
          syntaxOpen={syntaxOpen}
          onSyntax={() => {
            setSyntaxOpen(!syntaxOpen)
          }}
        />
        {syntaxOpen && (
          <SyntaxList
            indexer={opnorm(enabledIndexers[0]?.name ?? '') || 'kestrel'}
            onInsert={(text) => {
              setDraft((d) => (d.trim() ? `${d.trim()} ${text}` : text))
              focusQueryInput()
            }}
          />
        )}
        {q && expired && (
          <SearchExpired
            kept={snapshot !== undefined}
            onRun={() => {
              startSearch({ query: q, sort })
            }}
          />
        )}
        {q && snapshot && problems.length > 0 && (
          <QueryProblems query={snapshot.query} problems={problems} />
        )}
        {q && snapshot && !allFailed && (
          <IndexerNotices indexers={snapshot.indexers} onRetry={retry} disabled={offline} />
        )}
        {q && allFailed && (
          // Without the facts line the phone still needs a way to the filters,
          // for example to drop an indexer: filter.
          <Button
            size="sm"
            className="self-start min-[760px]:hidden"
            onClick={() => {
              setFiltersOpen(true)
            }}
          >
            {filterCount > 0 ? `Filters · ${String(filterCount)}` : 'Filters'}
          </Button>
        )}
        {showMeta && (
          <div className="flex min-h-8 flex-wrap items-center gap-x-3 gap-y-2 text-small text-mute">
            <span className="max-[759px]:basis-full">
              <b className="font-medium text-ink-2">
                {pending > 0
                  ? `${String(shown.length)} of ${String(total)} results`
                  : `${String(total)} ${total === 1 ? 'result' : 'results'}`}
              </b>{' '}
              · {merged} {merged === 1 ? 'duplicate' : 'duplicates'} merged · {answered} of{' '}
              {statuses.length} {statuses.length === 1 ? 'indexer' : 'indexers'} answered
            </span>
            <Button
              size="sm"
              className="min-[760px]:hidden"
              onClick={() => {
                setFiltersOpen(true)
              }}
            >
              {filterCount > 0 ? `Filters · ${String(filterCount)}` : 'Filters'}
            </Button>
            <label className="ml-auto flex items-center gap-2.5 max-[759px]:ml-0">
              Sort
              <Select
                value={sort}
                onChange={(e) => {
                  go(q, e.target.value as SearchSort)
                }}
                className="h-7.5 w-auto border-0 bg-(--btn) pr-8.5 pl-3 text-small font-medium"
              >
                {Object.entries(sortLabels).map(([value, label]) => (
                  <option key={value} value={value}>
                    {label}
                  </option>
                ))}
              </Select>
            </label>
          </div>
        )}
        {body}
      </section>

      <Dialog
        variant="sheet"
        open={filtersOpen}
        onClose={() => {
          setFiltersOpen(false)
        }}
        title="Filters"
        footer={
          <Button
            variant="primary"
            onClick={() => {
              setFiltersOpen(false)
            }}
          >
            Show results
          </Button>
        }
      >
        {filters(true)}
      </Dialog>
    </div>
  )
}
