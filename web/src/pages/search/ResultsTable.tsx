import { Fragment, useEffect, type KeyboardEvent, type Ref } from 'react'

import type { Category, SearchResult } from '../../api/types'
import { Badge } from '../../components/ui/Badge'
import { Icon } from '../../components/ui/Icon'
import { Kbd } from '../../components/ui/Kbd'
import { Menu } from '../../components/ui/Menu'
import { Table, Td, Th, THead, Tr } from '../../components/ui/Table'
import { breakName } from '../../lib/breakName'
import { cn } from '../../lib/cn'
import { formatAge, formatBytes } from '../../lib/format'

const interactive = 'button, input, a, select, textarea, [role="menuitem"]'

export interface GrabOptions {
  category?: string
  paused?: boolean
}

interface Props {
  results: SearchResult[]
  indexerCount: number
  /** Id of the highlighted result; the first one when null or gone. */
  focusedId: string | null
  onFocus: (id: string) => void
  expandedId: string | null
  onExpand: (id: string | null) => void
  menuFor: string | null
  onMenu: (id: string | null) => void
  categories: Category[]
  grabbing: ReadonlySet<string>
  onGrab: (result: SearchResult, opts?: GrabOptions) => void
  containerRef: Ref<HTMLDivElement>
}

export function ResultsTable(props: Props) {
  const {
    results,
    indexerCount,
    focusedId,
    onFocus,
    expandedId,
    onExpand,
    menuFor,
    onMenu,
    categories,
    grabbing,
    onGrab,
    containerRef,
  } = props

  // Tracked by id, so the highlight stays on the same release when the
  // order changes as indexers answer.
  const focused = Math.max(
    0,
    results.findIndex((r) => r.id === focusedId),
  )
  const current = results[focused]

  useEffect(() => {
    if (focusedId) {
      document.getElementById(`result-${focusedId}`)?.scrollIntoView({ block: 'nearest' })
    }
  }, [focusedId])

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // Keys typed on a button, link or menu belong to that control.
    const onControl = e.target instanceof Element && e.target.closest(interactive) !== null
    if (onControl || e.ctrlKey || e.metaKey || e.altKey) {
      return
    }
    const step = (d: number) => {
      e.preventDefault()
      const next = results[Math.min(Math.max(focused + d, 0), results.length - 1)]
      if (next) {
        onFocus(next.id)
      }
    }
    if (e.key === 'j' || e.key === 'ArrowDown') {
      step(1)
    } else if (e.key === 'k' || e.key === 'ArrowUp') {
      step(-1)
    } else if (e.key === 'Enter' && current) {
      e.preventDefault()
      if (e.shiftKey) {
        onMenu(current.id)
      } else if (!current.inQueue) {
        onGrab(current)
      }
    } else if ((e.key === 'o' || e.key === 'ArrowRight') && current) {
      e.preventDefault()
      onExpand(expandedId === current.id ? null : current.id)
    } else if (e.key === 'ArrowLeft') {
      onExpand(null)
    }
  }

  return (
    <div
      ref={containerRef}
      tabIndex={0}
      onKeyDown={onKeyDown}
      role="group"
      aria-activedescendant={current ? `result-${current.id}` : undefined}
      aria-label="Search results. j and k move, Enter grabs, o shows sources."
      className="rounded-lg focus-visible:outline-offset-4"
    >
      <Table>
        <THead>
          <tr>
            <Th className="w-full">Release</Th>
            <Th className="hidden xl:table-cell">Tags</Th>
            <Th className="text-right">Size</Th>
            <Th className="hidden text-right sm:table-cell">Age</Th>
            <Th className="hidden text-right 2xl:table-cell">Seen at</Th>
            <Th>
              <span className="sr-only">Grab</span>
            </Th>
          </tr>
        </THead>
        <tbody>
          {results.map((r, i) => (
            <Fragment key={r.id}>
              <Tr
                id={`result-${r.id}`}
                selected={i === focused}
                onClick={() => {
                  onFocus(r.id)
                }}
                className="group cursor-default"
              >
                <Td
                  mono
                  wrap
                  className="w-full max-w-0 py-2 [overflow-wrap:anywhere] sm:truncate sm:py-0 sm:whitespace-nowrap sm:[&_wbr]:hidden"
                  title={r.title}
                >
                  <button
                    type="button"
                    aria-expanded={expandedId === r.id}
                    aria-label={`Show sources for ${r.title}`}
                    onClick={() => {
                      onExpand(expandedId === r.id ? null : r.id)
                    }}
                    className="mr-1.5 inline-flex align-middle text-subtle hover:text-fg"
                  >
                    <Icon
                      name="chevronRight"
                      size={12}
                      className={cn('transition-transform', expandedId === r.id && 'rotate-90')}
                    />
                  </button>
                  {breakName(r.title)}
                </Td>
                <Td className="hidden xl:table-cell">
                  <Tags result={r} />
                </Td>
                <Td mono muted className="text-right">
                  {formatBytes(r.sizeBytes)}
                </Td>
                <Td mono muted className="hidden text-right sm:table-cell">
                  {r.publishedAt === null ? '–' : formatAge(r.publishedAt)}
                </Td>
                <Td mono muted className="hidden text-right 2xl:table-cell">
                  {r.sources.length}/{indexerCount}
                </Td>
                <Td className="text-right">
                  <GrabCell
                    result={r}
                    isFocused={i === focused}
                    menuFor={menuFor}
                    onMenu={onMenu}
                    categories={categories}
                    grabbing={grabbing}
                    onGrab={onGrab}
                  />
                </Td>
              </Tr>
              {expandedId === r.id && <SourcesRow result={r} />}
            </Fragment>
          ))}
        </tbody>
      </Table>
    </div>
  )
}

function Tags({ result }: { result: SearchResult }) {
  // Resolution and source decide most grabs; the rest is in the release
  // name and the facets.
  const { resolution, source, hdr } = result.info
  return (
    <span className="flex gap-1">
      {[resolution, source, hdr]
        .filter((t): t is string => t !== null)
        .map((t) => (
          <Badge key={t}>{t}</Badge>
        ))}
      {result.alreadyDownloaded && <Badge>downloaded</Badge>}
    </span>
  )
}

type GrabCellProps = Pick<Props, 'menuFor' | 'onMenu' | 'categories' | 'grabbing' | 'onGrab'> & {
  result: SearchResult
  isFocused: boolean
}

function GrabCell(props: GrabCellProps) {
  const { result, isFocused, menuFor, onMenu, categories, grabbing, onGrab } = props
  if (result.inQueue) {
    return <span className="text-xs text-info">Queued</span>
  }
  const busy = grabbing.has(result.id)
  const items = [
    ...categories.map((c) => ({
      label: c.name,
      hint: c.name.toLowerCase() === result.suggestedCategory.toLowerCase() ? 'default' : undefined,
      onSelect: () => {
        onGrab(result, { category: c.name })
      },
    })),
    {
      label: 'Grab paused',
      onSelect: () => {
        onGrab(result, { paused: true })
      },
    },
  ]
  // On pointer screens the buttons stay out of the way until the row is
  // hovered or focused, so the list reads as a palette; touch keeps them.
  const shown = isFocused || busy || menuFor === result.id
  return (
    <span className="inline-flex items-center gap-2">
      {isFocused && (
        <span
          aria-hidden="true"
          className="hidden items-center gap-1 text-xs text-muted md:inline-flex"
        >
          grab <Kbd>⏎</Kbd>
        </span>
      )}
      <span
        className={cn(
          'inline-flex',
          !shown &&
            'md:opacity-0 md:group-focus-within:opacity-100 md:group-hover:opacity-100 md:focus-within:opacity-100',
        )}
      >
        <button
          type="button"
          disabled={busy}
          onClick={(e) => {
            e.stopPropagation()
            onGrab(result)
          }}
          className={cn(
            'h-7 rounded-l-md border px-2.5 text-sm font-medium transition-colors disabled:opacity-50',
            'border-line-strong text-fg hover:bg-raised',
          )}
        >
          {busy ? 'Grabbing' : 'Grab'}
        </button>
        <Menu
          open={menuFor === result.id}
          onOpenChange={(open) => {
            onMenu(open ? result.id : null)
          }}
          label={`Grab ${result.title} into`}
          items={items}
          trigger={(t) => (
            <button
              type="button"
              aria-label="Grab into another category"
              {...t}
              className={cn(
                'h-7 rounded-r-md border border-l-0 px-1.5 transition-colors',
                'border-line-strong text-muted hover:bg-raised hover:text-fg',
              )}
            >
              <Icon name="chevronDown" size={12} />
            </button>
          )}
        />
      </span>
    </span>
  )
}

function SourcesRow({ result }: { result: SearchResult }) {
  return (
    <tr className="border-b border-line bg-surface">
      <td colSpan={6} className="px-3 py-3 pl-9">
        <p className="mb-2 font-mono text-xs break-all text-fg">{result.title}</p>
        <table className="text-xs">
          <tbody>
            {result.sources.map((s) => (
              <tr key={s.indexerId}>
                <td className="py-0.5 pr-6 text-fg">{s.indexerName}</td>
                <td className="py-0.5 pr-6 font-mono text-muted">
                  {s.publishedAt === null ? '–' : formatAge(s.publishedAt)}
                </td>
                <td className="py-0.5 pr-6 font-mono text-muted">
                  {s.grabs === null ? '–' : `${String(s.grabs)} grabs`}
                </td>
                <td className="py-0.5 pr-6 text-muted">{s.category}</td>
                <td className="py-0.5">
                  {isWebLink(s.detailsUrl) && (
                    <a
                      href={s.detailsUrl}
                      target="_blank"
                      rel="noreferrer noopener"
                      className="text-fg underline decoration-line-strong underline-offset-2 hover:decoration-fg"
                    >
                      details
                    </a>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </td>
    </tr>
  )
}

/** Indexer links are untrusted: only plain web links are rendered. */
function isWebLink(url: string | null): url is string {
  return url !== null && /^https?:\/\//i.test(url)
}
