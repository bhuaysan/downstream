import { useEffect, useRef, useState, type ReactNode } from 'react'

import type { Facet, FacetValue, Indexer, IndexerSearchStatus } from '../../api/types'
import { Checkbox, Radio } from '../../components/ui/Choice'
import { Input } from '../../components/ui/Field'
import { StatusDot, type StateKind } from '../../components/ui/State'
import {
  hasValue,
  negatedValues,
  operatorValues,
  opnorm,
  parseGb,
  readSizeRange,
  setOperator,
  setSizeRange,
  toggleValue,
  withoutNegated,
  tokenize,
} from './queryText'

interface Props {
  query: string
  facets: Facet[]
  /** Enabled indexers, so one left out by indexer: can be ticked again. */
  indexers: Indexer[]
  /** Indexer states of the current search; undefined while it starts. */
  statuses: IndexerSearchStatus[] | undefined
  onQuery: (next: string) => void
  /** False in the phone sheet, whose own header says "Filters". */
  title?: boolean
}

// Every filter edits the query text, which stays the whole truth
// (docs/api.md, Search). Counts are disjunctive (docs/search.md, Facets): a
// group counts without its own selection, so a second value can be ticked
// next to the first.
const prefix: Record<Facet['key'], string> = {
  category: 'cat',
  resolution: 'res',
  source: 'source',
  codec: 'codec',
  hdr: 'hdr',
  audio: 'audio',
  group: 'group',
  indexer: 'indexer',
  size: 'size',
  age: 'age',
}

// Prototype order, with the groups it does not show (HDR, audio, group,
// age) placed next to their neighbours. Size is the range fields.
const checkboxGroups: Facet['key'][] = ['resolution', 'source', 'codec', 'hdr', 'audio', 'group']

const collapsed = 6

export function FilterColumn(props: Props) {
  const { query, facets, indexers, statuses, title = true } = props
  const root = useRef<HTMLDivElement>(null)

  // A change starts a new search and the groups re-render as its counts
  // arrive; the control that made the change gets its focus back.
  const refocus = useRef<string | null>(null)
  const onQuery = (next: string) => {
    const el = document.activeElement
    refocus.current =
      el instanceof HTMLElement && root.current?.contains(el) ? (el.dataset.focusKey ?? null) : null
    props.onQuery(next)
  }
  useEffect(() => {
    const key = refocus.current
    if (key === null) {
      return
    }
    // Focus fell back to an ancestor (the body, or the sheet's dialog) when
    // the control re-rendered; anywhere else means the user moved on.
    const active = document.activeElement
    if (active !== null && !active.contains(root.current)) {
      refocus.current = null
      return
    }
    const el = root.current?.querySelector<HTMLElement>(`[data-focus-key="${CSS.escape(key)}"]`)
    if (el) {
      el.focus()
      refocus.current = null
    }
  })

  const facet = (key: Facet['key']) => facets.find((f) => f.key === key)
  const hasFilters = tokenize(query).some((t) => t.kind === 'operator')
  const clear = () => {
    onQuery(
      tokenize(query)
        .filter((t) => t.kind !== 'operator' && t.kind !== 'space')
        .map((t) => t.text)
        .join(' '),
    )
  }
  return (
    <div ref={root} className="flex flex-col">
      <div className="flex min-h-10 items-baseline justify-between gap-4 empty:hidden">
        {title && <h2 className="text-title">Filters</h2>}
        {hasFilters && (
          <button
            type="button"
            onClick={clear}
            className="ml-auto rounded-part text-small text-mute underline decoration-hair underline-offset-3 hover:text-ink hover:decoration-current"
          >
            Clear filters
          </button>
        )}
      </div>
      <OneOf
        title="Category"
        name="cat"
        any="All"
        facet={facet('category')}
        query={query}
        onQuery={onQuery}
        hideEmpty
      />
      {checkboxGroups.map((key) => {
        const f = facet(key)
        return f ? <AnyOf key={key} facet={f} query={query} onQuery={onQuery} /> : null
      })}
      <SizeRange query={query} onQuery={onQuery} />
      <OneOf
        title="Age"
        name="age"
        any="Any time"
        facet={facet('age')}
        query={query}
        onQuery={onQuery}
        hideEmpty
      />
      <IndexerGroup
        query={query}
        facet={facet('indexer')}
        indexers={indexers}
        statuses={statuses}
        onQuery={onQuery}
      />
    </div>
  )
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <fieldset className="mb-3.5 min-w-0">
      <legend className="h-5.5 text-label font-medium text-mute">{title}</legend>
      {children}
    </fieldset>
  )
}

/**
 * Values of the facet plus any of its operators the query names that the
 * facet did not list (a value with no result), so they can be unticked.
 */
function valuesWithActive(facet: Facet, query: string): FacetValue[] {
  const listed = facet.values
  const name = prefix[facet.key]
  const extra = operatorValues(query, name)
    .map((value) => ({ value, count: 0, operator: `${name}:${value}` }))
    .filter((v) => !listed.some((l) => hasValue(v.operator, l.operator)))
  return [...listed, ...extra]
}

/** A group where values combine with OR: resolution, source, codec … */
function AnyOf({
  facet,
  query,
  onQuery,
}: {
  facet: Facet
  query: string
  onQuery: (q: string) => void
}) {
  const [expanded, setExpanded] = useState(false)
  const values = valuesWithActive(facet, query)
  if (values.length === 0) {
    return null
  }
  const shown = values.filter((v, i) => expanded || i < collapsed || hasValue(query, v.operator))
  return (
    <Group title={facet.label}>
      {shown.map((v) => (
        <Checkbox
          key={v.operator}
          label={v.value}
          count={v.count}
          data-focus-key={v.operator}
          checked={hasValue(query, v.operator)}
          onChange={() => {
            onQuery(toggleValue(query, v.operator))
          }}
        />
      ))}
      {values.length > shown.length || expanded ? (
        <button
          type="button"
          aria-expanded={expanded}
          onClick={() => {
            setExpanded(!expanded)
          }}
          className="mt-0.5 rounded-part text-small text-mute underline decoration-hair underline-offset-3 hover:text-ink hover:decoration-current"
        >
          {expanded ? 'Show fewer' : `Show all ${String(values.length)}`}
        </button>
      ) : null}
    </Group>
  )
}

/** A group with one value at a time: category (as in the prototype), age. */
function OneOf(props: {
  title: string
  name: string
  any: string
  facet: Facet | undefined
  query: string
  onQuery: (q: string) => void
  hideEmpty?: boolean
}) {
  const { title, name, any, facet, query, onQuery, hideEmpty = false } = props
  const values = facet ? valuesWithActive(facet, query) : []
  if (values.length === 0 && hideEmpty) {
    return null
  }
  const chosen = operatorValues(query, name)
  // Category counts add up to the results without a category filter; age
  // buckets overlap, so "Any time" has no count.
  const total = name === 'cat' ? values.reduce((sum, v) => sum + v.count, 0) : undefined
  const group = `filter-${name}`
  return (
    <Group title={title}>
      <Radio
        name={group}
        label={any}
        count={total}
        data-focus-key={`${name}:`}
        checked={chosen.length === 0}
        onChange={() => {
          onQuery(setOperator(query, name, []))
        }}
      />
      {values.map((v) => (
        <Radio
          key={v.operator}
          name={group}
          label={v.value}
          count={v.count}
          data-focus-key={v.operator}
          checked={hasValue(query, v.operator)}
          onChange={() => {
            onQuery(setOperator(query, name, [v.operator]))
          }}
        />
      ))}
    </Group>
  )
}

function SizeRange({ query, onQuery }: { query: string; onQuery: (q: string) => void }) {
  const fromQuery = readSizeRange(query)
  const [draft, setDraft] = useState({ min: fromQuery.min, max: fromQuery.max })
  const [seen, setSeen] = useState(query)
  if (query !== seen) {
    setSeen(query)
    setDraft({ min: fromQuery.min, max: fromQuery.max })
  }
  const min = draft.min.trim() === '' ? '' : parseGb(draft.min)
  const max = draft.max.trim() === '' ? '' : parseGb(draft.max)
  const apply = () => {
    if (min === null || max === null) {
      return
    }
    if (min === fromQuery.min && max === fromQuery.max) {
      return
    }
    onQuery(setSizeRange(query, fromQuery, min, max))
  }
  const field = (end: 'min' | 'max', label: string, placeholder: string) => (
    <Input
      inputMode="decimal"
      aria-label={label}
      data-focus-key={`size-${end}`}
      placeholder={placeholder}
      value={draft[end]}
      aria-invalid={(end === 'min' ? min : max) === null || undefined}
      onChange={(e) => {
        setDraft({ ...draft, [end]: e.target.value })
      }}
      onBlur={apply}
      onKeyDown={(e) => {
        if (e.key === 'Enter') {
          e.preventDefault()
          apply()
        }
      }}
      className="h-8.5 px-2.5 text-small"
    />
  )
  return (
    <Group title="Size">
      <div className="flex items-center gap-2 text-small text-mute">
        {field('min', 'Minimum size in GB', 'Min GB')}
        <span aria-hidden="true">to</span>
        {field('max', 'Maximum size in GB', 'Max GB')}
      </div>
      {(min === null || max === null) && (
        <p className="mt-1 text-small text-fail">Use a number of GB, like 2 or 1.5.</p>
      )}
    </Group>
  )
}

function IndexerGroup(props: {
  query: string
  facet: Facet | undefined
  indexers: Indexer[]
  statuses: IndexerSearchStatus[] | undefined
  onQuery: (q: string) => void
}) {
  const { query, facet, indexers, statuses, onQuery } = props
  if (indexers.length === 0) {
    return null
  }
  const opFor = (ix: Indexer) =>
    facet?.values.find((v) => v.value === ix.name)?.operator ??
    `indexer:${opnorm(ix.name) || ix.id}`
  // An indexer is named by its operator value or its id (search-syntax.md).
  const names = (ix: Indexer) => [opFor(ix), `indexer:${ix.id}`]
  const named = operatorValues(query, 'indexer')
  const left = negatedValues(query, 'indexer')
  const matches = (ix: Indexer, value: string) =>
    names(ix).some((op) => hasValue(`indexer:${value}`, op))
  const isOn = (ix: Indexer) =>
    !left.some((v) => matches(ix, v)) && (named.length === 0 || named.some((v) => matches(ix, v)))
  const someAnswered = statuses?.some((s) => s.state !== 'searching') ?? false

  // With no indexer: in the query every indexer is asked and ticked.
  // Unticking one names all the others; ticking the last one left out
  // removes the operators again.
  const toggle = (ix: Indexer) => {
    const on = indexers.filter((other) => (other.id === ix.id ? !isOn(ix) : isOn(other)))
    // The column rewrites indexer: as a whole, -indexer: included.
    onQuery(
      setOperator(
        withoutNegated(query, 'indexer'),
        'indexer',
        on.length === indexers.length ? [] : on.map(opFor),
      ),
    )
  }
  const onCount = indexers.filter(isOn).length

  return (
    <Group title="Indexer">
      {indexers.map((ix) => {
        const status = statuses?.find((s) => s.indexerId === ix.id)
        if (status?.state === 'searching') {
          return (
            <StateRow key={ix.id} state="running" name={ix.name}>
              {someAnswered ? 'still searching' : 'searching'}
            </StateRow>
          )
        }
        if (status?.state === 'failed' || status?.state === 'timeout') {
          return (
            <StateRow key={ix.id} state="failed" name={ix.name} fail>
              {status.state === 'timeout' ? 'timed out' : 'failed'}
            </StateRow>
          )
        }
        const count = facet?.values.find((v) => v.value === ix.name)?.count ?? 0
        const on = isOn(ix)
        return (
          <Checkbox
            key={ix.id}
            label={ix.name}
            // While a new search starts there are no states yet.
            count={status ? count : statuses ? 'not asked' : undefined}
            data-focus-key={opFor(ix)}
            checked={on}
            // The last ticked indexer stays: unticking it would ask none.
            disabled={on && onCount === 1}
            onChange={() => {
              toggle(ix)
            }}
          />
        )
      })}
    </Group>
  )
}

/** A row in the shape of a checkbox row, with a state shape instead. */
export function StateRow(props: {
  state: StateKind
  name: string
  fail?: boolean
  children: ReactNode
}) {
  return (
    <div className="flex min-h-[26px] items-center gap-2.5 text-ink-2 pointer-coarse:min-h-11">
      <StatusDot state={props.state} className="mx-[3px]" />
      <span className="min-w-0 flex-1">{props.name}</span>
      <span className={props.fail ? 'text-small text-fail' : 'text-small text-mute'}>
        {props.children}
      </span>
    </div>
  )
}
