import { Fragment, useEffect, type KeyboardEvent, type Ref } from 'react'

import type { Category, SearchResult } from '../../api/types'
import { Button } from '../../components/ui/Button'
import { Icon } from '../../components/ui/Icon'
import { Menu } from '../../components/ui/Menu'
import { State } from '../../components/ui/State'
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
  /** Id of the highlighted result; the first one when null or gone. */
  focusedId: string | null
  onFocus: (id: string) => void
  expandedId: string | null
  onExpand: (id: string | null) => void
  menuFor: string | null
  onMenu: (id: string | null) => void
  categories: Category[]
  grabbing: ReadonlySet<string>
  /** Results grabbed from this page, shown as queued until the search says so. */
  grabbed: ReadonlySet<string>
  /** Grabbed and still travelling into the run bar. */
  landing: ReadonlySet<string>
  onGrab: (result: SearchResult, opts?: GrabOptions) => void
  containerRef: Ref<HTMLDivElement>
}

/** The parsed attributes as one muted line, not badges. */
function attributes(r: SearchResult): string {
  const { resolution, source, hdr, codec, audio, season, episode } = r.info
  const pad = (n: number) => String(n).padStart(2, '0')
  const marker =
    season === null
      ? null
      : episode === null || episode < 0
        ? `S${pad(season)}`
        : `S${pad(season)}E${pad(episode)}`
  return [resolution, source, hdr, codec, audio, marker]
    .filter((t): t is string => t !== null && t !== '')
    .join(' · ')
}

function sourcesText(r: SearchResult): string {
  return `${String(r.sources.length)} ${r.sources.length === 1 ? 'indexer' : 'indexers'}`
}

function ageText(r: SearchResult): string {
  return r.publishedAt === null ? 'no date' : formatAge(r.publishedAt)
}

export function ResultsTable(props: Props) {
  const { results, focusedId, onFocus, expandedId, onExpand, onMenu, onGrab, containerRef } = props

  // Tracked by id, so the highlight stays on the same release when the
  // order changes as indexers answer.
  const focused = Math.max(
    0,
    results.findIndex((r) => r.id === focusedId),
  )
  const current = results[focused]
  const queued = (r: SearchResult) => r.inQueue || props.grabbed.has(r.id)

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
      } else if (!queued(current) && !props.grabbing.has(current.id)) {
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
      className="-mx-3 rounded-surface focus-visible:outline-offset-0"
    >
      <Table className="overflow-x-visible">
        <THead>
          <tr className="max-[759px]:hidden">
            <Th>Release</Th>
            <Th className="w-20 text-right">Size</Th>
            <Th className="w-16 text-right">Age</Th>
            <Th className="w-26">Sources</Th>
            <Th className="w-33">State</Th>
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
                <Td wrap className="py-2 max-[759px]:py-3">
                  <span
                    data-flight-source
                    className="block leading-[1.3] [overflow-wrap:anywhere] text-ink"
                  >
                    {breakName(r.title)}
                  </span>
                  {attributes(r) && (
                    <span className="mt-0.5 block text-label text-mute">{attributes(r)}</span>
                  )}
                  <span className="mt-1 hidden text-label text-mute max-[759px]:block">
                    {formatBytes(r.sizeBytes)} · {ageText(r)} · {sourcesText(r)}
                    {r.alreadyDownloaded && !queued(r) && ' · downloaded before'}
                  </span>
                </Td>
                <Td muted className="text-right max-[759px]:hidden">
                  {formatBytes(r.sizeBytes)}
                </Td>
                <Td muted className="text-right max-[759px]:hidden">
                  {r.publishedAt === null ? '–' : formatAge(r.publishedAt)}
                </Td>
                <Td muted className="max-[759px]:hidden">
                  <button
                    type="button"
                    aria-expanded={expandedId === r.id}
                    aria-label={`${sourcesText(r)}: show the sources of ${r.title}`}
                    onClick={(e) => {
                      e.stopPropagation()
                      onExpand(expandedId === r.id ? null : r.id)
                    }}
                    className="inline-flex items-center gap-1 rounded-part hover:text-ink"
                  >
                    {sourcesText(r)}
                    <Icon
                      name="chevronDown"
                      size={12}
                      className={cn('transition-transform', expandedId === r.id && 'rotate-180')}
                    />
                  </button>
                </Td>
                <Td className="max-[759px]:w-auto max-[759px]:pl-0 max-[759px]:text-right">
                  <GrabCell {...props} result={r} isFocused={i === focused} queued={queued(r)} />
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

type GrabCellProps = Props & {
  result: SearchResult
  isFocused: boolean
  queued: boolean
}

// Grab states: hidden until the row is hovered, focused or selected (on a
// fine pointer; touch, or no pointer at all, always shows it), "Grabbing" while the NZB is
// fetched, then "Queued". A release downloaded before says so and offers
// Grab again on hover.
function GrabCell(props: GrabCellProps) {
  const { result, isFocused, queued, menuFor, onMenu, categories, grabbing, onGrab } = props
  if (queued) {
    return (
      <State
        state="idle"
        className={cn('transition-opacity', props.landing.has(result.id) && 'opacity-60')}
      >
        Queued
      </State>
    )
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
  const shown = isFocused || busy || menuFor === result.id
  const reveal = 'pointer-fine:group-focus-within:opacity-100 pointer-fine:group-hover:opacity-100'
  return (
    <span className="inline-grid items-center [&>*]:col-start-1 [&>*]:row-start-1">
      {result.alreadyDownloaded && (
        <State
          state="ok"
          className={cn(
            'transition-opacity max-[759px]:hidden pointer-fine:group-focus-within:opacity-0 pointer-fine:group-hover:opacity-0 not-pointer-fine:hidden',
            shown && 'opacity-0',
          )}
        >
          Downloaded
        </State>
      )}
      <span
        className={cn(
          'inline-flex items-center gap-1 transition-opacity',
          !shown && 'pointer-fine:opacity-0',
          !shown && reveal,
        )}
      >
        <Button
          variant="primary"
          size="sm"
          loading={busy}
          aria-label={busy ? `Grabbing ${result.title}` : `Grab ${result.title}`}
          onClick={(e) => {
            e.stopPropagation()
            onGrab(result)
          }}
          className={cn(
            'max-[759px]:h-11 max-[759px]:border-(--btn-edge) max-[759px]:bg-transparent max-[759px]:text-ink',
            // Without hover every row shows Grab; frost stays on the focused row only.
            !shown && 'not-pointer-fine:border-(--btn-edge) not-pointer-fine:bg-transparent not-pointer-fine:text-ink',
          )}
        >
          {busy ? 'Grabbing' : 'Grab'}
        </Button>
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
              aria-label={`Grab ${result.title} into another category or paused`}
              disabled={busy}
              {...t}
              className="inline-flex h-7.5 w-7 items-center justify-center rounded-control text-mute transition-colors hover:bg-(--btn) hover:text-ink disabled:opacity-50 max-[759px]:hidden"
            >
              <Icon name="chevronDown" size={14} />
            </button>
          )}
        />
      </span>
    </span>
  )
}

function SourcesRow({ result }: { result: SearchResult }) {
  return (
    <tr className="bg-page">
      <td colSpan={5} className="px-3 pt-1 pb-3">
        <table className="text-small">
          <tbody>
            {result.sources.map((s) => (
              <tr key={s.indexerId}>
                <td className="py-0.5 pr-6 text-ink-2">{s.indexerName}</td>
                <td className="py-0.5 pr-6 text-mute">
                  {s.publishedAt === null ? 'no date' : formatAge(s.publishedAt)}
                </td>
                <td className="py-0.5 pr-6 text-mute">
                  {s.grabs === null ? 'grabs unknown' : `${String(s.grabs)} grabs`}
                </td>
                <td className="py-0.5 pr-6 text-mute">{s.category}</td>
                <td className="py-0.5">
                  {isWebLink(s.detailsUrl) && (
                    <a
                      href={s.detailsUrl}
                      target="_blank"
                      rel="noreferrer noopener"
                      className="text-ink-2 underline decoration-hair underline-offset-3 hover:text-ink hover:decoration-current"
                    >
                      Details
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
