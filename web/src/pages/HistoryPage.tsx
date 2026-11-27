import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect, useRef, useState, type JSX } from 'react'

import { useCategories, useHistory } from '../api/queries'
import type { HistoryItem } from '../api/types'
import { useConnection } from '../api/useConnection'
import { DeleteJobsDialog } from '../components/DeleteJobsDialog'
import { JobDetailDrawer } from '../components/JobDetailDrawer'
import { Button } from '../components/ui/Button'
import { HistoryFilters } from './history/HistoryFilters'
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
import { HistoryTable } from './history/HistoryTable'
import type { RowHandlers } from './history/rowHandlers'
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

  const [focusedId, setFocusedId] = useState<string | null>(null)
  const [menuFor, setMenuFor] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<HistoryItem | null>(null)
  const listRef = useRef<HTMLDivElement>(null)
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
  const { hasNextPage, isFetchingNextPage, isFetchNextPageError, fetchNextPage } = history
  // A failed page waits for "Try again"; scrolling alone would retry it in a loop.
  const autoLoad = hasNextPage && !isFetchNextPageError

  useEffect(() => {
    const el = sentinelRef.current
    if (!el || !autoLoad) {
      return
    }
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting) && !isFetchingNextPage) {
        void fetchNextPage()
      }
    })
    observer.observe(el)
    return () => {
      observer.disconnect()
    }
  }, [autoLoad, isFetchingNextPage, fetchNextPage, items?.length])

  const setFilters = (next: Filters) => {
    void navigate({ to: '/history', search: historySearch(next) })
  }
  const clearFilters = () => {
    setFilters({})
  }
  const closeDrawer = () => {
    void navigate({ to: '/history', search: historySearch(filters) })
  }

  const handlers: RowHandlers = {
    onFocus: (id) => {
      setFocusedId(id)
      listRef.current?.focus()
    },
    onOpen: (item) => {
      void navigate({
        to: '/history/$jobId',
        params: { jobId: item.id },
        search: historySearch(filters),
      })
    },
    onRetry: (item, stage) => void actions.retry(item, stage),
    onDelete: setDeleting,
  }

  return (
    <div className="flex flex-col gap-4 px-4 pt-5 pb-(--shell-bottom) md:px-6">
      <h1 className="sr-only">History</h1>
      {items?.length === 0 && !hasFilters(filters) ? (
        <HistoryEmpty />
      ) : (
        <>
          <HistoryFilters
            filters={filters}
            failedCount={failedCount}
            categories={categories.data ?? []}
            onChange={setFilters}
          />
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
            <div className="flex flex-col items-center gap-3">
              <div className="w-full">
                <HistoryTable
                  items={items}
                  focusedId={focusedId}
                  flashing={flashing}
                  disabled={offline}
                  handlers={handlers}
                  menuFor={menuFor}
                  onMenu={setMenuFor}
                  containerRef={listRef}
                />
              </div>
              {isFetchNextPageError ? (
                <HistoryMoreError
                  message={history.error.message}
                  loading={isFetchingNextPage}
                  onRetry={() => {
                    void fetchNextPage()
                  }}
                />
              ) : (
                hasNextPage && (
                  <div ref={sentinelRef}>
                    <Button
                      icon="arrowDown"
                      loading={isFetchingNextPage}
                      onClick={() => {
                        void fetchNextPage()
                      }}
                    >
                      Show more
                    </Button>
                  </div>
                )
              )}
            </div>
          )}
        </>
      )}

      <JobDetailDrawer
        jobId={openId}
        onClose={closeDrawer}
        onRetry={(job, stage) => {
          void actions.retry(job, stage).then((done) => {
            if (done) {
              closeDrawer()
            }
          })
        }}
        onRemove={(job, deleteFiles) => actions.remove([job], deleteFiles)}
      />
      <DeleteJobsDialog
        jobs={deleting && !offline ? [deleting] : []}
        fromHistory
        onClose={() => {
          setDeleting(null)
        }}
        onConfirm={(deleteFiles) => {
          const target = deleting
          setDeleting(null)
          if (target) {
            void actions.remove([target], deleteFiles)
          }
        }}
      />
    </div>
  )
}
