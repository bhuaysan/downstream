import { useState } from 'react'

import type { Facet } from '../../api/types'
import { cn } from '../../lib/cn'
import { hasOperator } from './queryText'

interface Props {
  facets: Facet[]
  query: string
  onToggle: (operator: string) => void
}

const collapsedCount = 5

// Facets edit the query text: picking a value adds its operator, picking it
// again removes it. The query bar always shows the full search.
export function FacetPanel({ facets, query, onToggle }: Props) {
  return (
    <nav aria-label="Filters" className="flex flex-col gap-4">
      {facets
        .filter((f) => f.values.length > 0)
        .map((f) => (
          <FacetGroup key={f.key} facet={f} query={query} onToggle={onToggle} />
        ))}
    </nav>
  )
}

function FacetGroup({
  facet,
  query,
  onToggle,
}: {
  facet: Facet
  query: string
  onToggle: (op: string) => void
}) {
  const [expanded, setExpanded] = useState(false)
  const values = expanded ? facet.values : facet.values.slice(0, collapsedCount)
  return (
    <section>
      <h3 className="mb-1 px-2 text-label font-medium text-mute">{facet.label}</h3>
      <ul className="flex flex-col">
        {values.map((v) => {
          const active = hasOperator(query, v.operator)
          return (
            <li key={v.operator}>
              <button
                type="button"
                aria-pressed={active}
                title={v.operator}
                onClick={() => {
                  onToggle(v.operator)
                }}
                className={cn(
                  'flex w-full items-center justify-between gap-2 rounded-control px-2 py-1 text-left text-small transition-colors',
                  active ? 'bg-rise text-ink' : 'text-mute hover:bg-rise/60 hover:text-ink',
                )}
              >
                <span className="truncate">{v.value}</span>
                <span className="text-label text-mute">{v.count}</span>
              </button>
            </li>
          )
        })}
      </ul>
      {facet.values.length > collapsedCount && (
        <button
          type="button"
          onClick={() => {
            setExpanded(!expanded)
          }}
          className="mt-0.5 px-2 text-label text-mute hover:text-ink"
        >
          {expanded ? 'Show fewer' : `Show all ${String(facet.values.length)}`}
        </button>
      )}
    </section>
  )
}
