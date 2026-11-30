import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect, useRef, useState, type JSX } from 'react'

import { useCategories, useHistory } from '../api/queries'
import type { HistoryItem, RetryStage } from '../api/types'
import { useConnection } from '../api/useConnection'
import { Button } from '../components/ui/Button'
import { HistoryDeepLink } from './history/HistoryDeepLink'
import { HistoryFilters, StatusChips } from './history/HistoryFilters'
import { HistoryList } from './history/HistoryList'
import {
  categoryOption,
  hasFilters,
  historySearch,
  parseHistoryFilters,
  toQuery,
  type HistoryFilters as Filters,
} from './history/historyParams'
import {
  HistoryEmpty,
  HistoryError,
  HistoryMoreError,
  HistoryNoMatches,
  HistorySkeleton,
} from './history/HistoryStates'
import { useHistoryActions } from './history/useHistoryActions'
import { useNewFlash } from './history/useNewFlash'

/** The history id in /history/<id>, or null on /history. */
function jobIdFrom(pathname: string): string | null {
  const match = /^\/history\/([^/]+)/.exec(pathname)
  return match?.[1] ? decodeURIComponent(match[1]) : null
}

export function HistoryPage(): JSX.Element {
  const navigate = useNavigate()
  // Read from the raw location: the typed route API loops back through the router types.
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const searchStr = useRouterState({ select: (s) => s.location.searchStr })
  const openId = jobIdFrom(pathname)
  const filters = parseHistoryFilters(searchStr)
  const history = useHistory(toQuery(filters))
  const categories = useCategories()
  const actions = useHistoryActions()
  const offline = useConnection() === 'offline'

  const [confirmFor, setConfirmFor] = useState<string | null>(null)
  // The entry a retry or delete is running for. Its row or deep link must
  // not show the queued job the daemon reports while the lists refetch.
  const [acting, setActing] = useState<{ id: string; stage: RetryStage | null } | null>(null)
  // Set while a retry or delete runs, before the re-render that shows it.
  const actingRef = useRef(false)
  // The open entry that just left the history; its panel stays hidden until
  // the page has closed it.
  const [left, setLeft] = useState<string | null>(null)
  // Back, Forward or a link to another entry closes an open delete question.
  const [shownId, setShownId] = useState(openId)
  if (shownId !== openId) {
    setShownId(openId)
    setConfirmFor(null)
    setLeft(null)
  }
  const headingRef = useRef<HTMLHeadingElement>(null)
  const sentinelRef = useRef<HTMLDivElement>(null)

  const pages = history.data?.pages
  const items = pages?.flatMap((p) => p.items)
  const flashing = useNewFlash(items ?? [])
  // Keeps the Failed count while a changed filter is loading.
  const [failedCount, setFailedCount] = useState(0)
  const freshCount = pages?.[0]?.failedCount
  if (freshCount !== undefined && freshCount !== failedCount) {
    setFailedCount(freshCount)
  }
  const { hasNextPage, isFetching, isFetchingNextPage, isFetchNextPageError, fetchNextPage } =
    history
  // A failed page waits for "Try again"; scrolling alone would retry it in a loop.
  const autoLoad = hasNextPage && !isFetchNextPageError
  // While the first page refetches, a next-page fetch would cancel that
  // refetch and leave the newest entry out. Skip it; the observer below
  // re-arms when the refetch settles (isFetching is a dependency).
  const loadOlder = () => {
    if (!isFetching) {
      void fetchNextPage({ cancelRefetch: false })
    }
  }

  useEffect(() => {
    const el = sentinelRef.current
    if (!el || !autoLoad) {
      return
    }
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting) && !isFetchingNextPage && !isFetching) {
        void fetchNextPage({ cancelRefetch: false })
      }
    })
    observer.observe(el)
    return () => {
      observer.disconnect()
    }
  }, [autoLoad, isFetching, isFetchingNextPage, fetchNextPage, items?.length])

  // A link straight to /history/<id> scrolls its row into view once.
  const firstLoad = useRef(true)
  const openLoaded = openId !== null && items?.some((i) => i.id === openId) === true
  const loaded = items !== undefined
  useEffect(() => {
    if (!loaded || !firstLoad.current) {
      return
    }
    firstLoad.current = false
    if (openId && openLoaded) {
      document
        .querySelector(`[data-rowbtn="${CSS.escape(openId)}"]`)
        ?.scrollIntoView({ block: 'center' })
    }
  }, [loaded, openId, openLoaded])

  const setFilters = (next: Filters) => {
    void navigate({ to: '/history', search: historySearch(next) })
  }
  const clearFilters = () => {
    setFilters({})
  }
  const open = (id: string | null) => {
    setConfirmFor(null)
    if (id === null) {
      void navigate({ to: '/history', search: historySearch(filters), resetScroll: false })
    } else {
      void navigate({
        to: '/history/$jobId',
        params: { jobId: id },
        search: historySearch(filters),
        resetScroll: false,
      })
    }
  }
  // Close the open entry and put focus somewhere that stays.
  const close = () => {
    open(null)
    headingRef.current?.focus()
  }
  // One retry or delete at a time; a held key or a double click sends nothing more.
  const act = async (item: HistoryItem, stage: RetryStage | null, run: () => Promise<boolean>) => {
    if (actingRef.current) {
      return
    }
    actingRef.current = true
    setActing({ id: item.id, stage })
    const done = await run()
    actingRef.current = false
    setActing(null)
    if (done && item.id === openId) {
      setLeft(item.id)
      close()
    }
  }
  const retry = (item: HistoryItem, stage: RetryStage) =>
    act(item, stage, () => actions.retry(item, stage))
  const remove = (item: HistoryItem, deleteFiles: boolean) =>
    act(item, null, () => actions.remove([item], deleteFiles))

  const nothingYet = items?.length === 0 && !hasFilters(filters)
  const filterProps = {
    filters,
    failedCount,
    onChange: setFilters,
  }

  return (
    <div className="grid flex-1 grid-cols-[288px_minmax(0,1fr)] max-[759px]:grid-cols-[minmax(0,1fr)]">
      <aside
        aria-label="Filters"
        className="sticky top-(--shell-top) max-h-[calc(100dvh-var(--shell-top))] min-h-[calc(100dvh-var(--shell-top))] self-start overflow-y-auto border-r border-hair pt-6 pr-6 pb-(--shell-bottom) pl-8 [scrollbar-width:none] max-[759px]:hidden"
      >
        {nothingYet ? (
          <>
            <h2 className="mb-4 flex min-h-10 items-center text-title">Filters</h2>
            <p className="text-small text-mute">Nothing to filter yet.</p>
          </>
        ) : (
          <HistoryFilters {...filterProps} categories={categories.data ?? []} />
        )}
      </aside>

      <section className="min-w-0 px-8 pt-6 pb-(--shell-bottom) max-[759px]:px-4 max-[759px]:pt-4">
        <div className="mb-2 flex min-h-10 items-baseline justify-between gap-4">
          <h1 ref={headingRef} tabIndex={-1} className="text-title">
            History
          </h1>
          {!nothingYet && <span className="text-small text-mute">newest first</span>}
        </div>
        {nothingYet ? (
          <HistoryEmpty />
        ) : (
          <>
            <StatusChips {...filterProps} />
            {openId !== null &&
              items !== undefined &&
              !openLoaded &&
              acting?.id !== openId &&
              left !== openId && (
                <HistoryDeepLink
                  key={openId}
                  jobId={openId}
                  disabled={offline}
                  confirming={confirmFor === openId}
                  onConfirmChange={(next) => {
                    setConfirmFor(next ? openId : null)
                  }}
                  onClose={close}
                  onRetry={retry}
                  onDelete={remove}
                />
              )}
            {items === undefined ? (
              history.isError ? (
                <HistoryError
                  message={history.error.message}
                  onRetry={() => {
                    void history.refetch()
                  }}
                  onClear={hasFilters(filters) ? clearFilters : undefined}
                />
              ) : (
                <HistorySkeleton />
              )
            ) : items.length === 0 ? (
              <HistoryNoMatches
                filters={{
                  ...filters,
                  category: categoryOption(filters.category, categories.data ?? []),
                }}
                onClear={clearFilters}
              />
            ) : (
              <>
                <HistoryList
                  items={items}
                  openId={openId}
                  flashing={flashing}
                  disabled={offline}
                  confirmFor={confirmFor}
                  acting={acting}
                  onToggle={(item) => {
                    open(item.id === openId ? null : item.id)
                  }}
                  onConfirmChange={(item, next) => {
                    setConfirmFor(next ? item.id : null)
                  }}
                  onRetry={retry}
                  onDelete={remove}
                />
                <div className="-mx-3 flex min-h-8 flex-wrap items-center justify-between gap-3 border-t border-rise px-3 py-1 text-small text-mute">
                  <span>
                    {items.length} {items.length === 1 ? 'entry' : 'entries'}
                    {hasNextPage ? ' so far' : ''}
                  </span>
                  {!isFetchNextPageError && hasNextPage && (
                    <div ref={sentinelRef}>
                      <Button
                        size="sm"
                        variant="ghost"
                        loading={isFetchingNextPage}
                        onClick={loadOlder}
                      >
                        Show older entries
                      </Button>
                    </div>
                  )}
                </div>
                {isFetchNextPageError && (
                  <div className="mt-3">
                    <HistoryMoreError
                      message={history.error.message}
                      loading={isFetchingNextPage}
                      onRetry={loadOlder}
                    />
                  </div>
                )}
              </>
            )}
          </>
        )}
      </section>
    </div>
  )
}
