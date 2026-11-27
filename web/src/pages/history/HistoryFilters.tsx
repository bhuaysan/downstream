import { useEffect, useRef, useState } from 'react'

import type { Category } from '../../api/types'
import { Input, Select } from '../../components/ui/Field'
import { cn } from '../../lib/cn'
import { categoryOption, type HistoryFilters as Filters } from './historyParams'

interface Props {
  filters: Filters
  failedCount: number
  categories: Category[]
  onChange: (next: Filters) => void
}

const debounceMs = 250

const chip =
  'inline-flex h-7 items-center gap-1.5 rounded-control border px-2.5 text-small font-medium transition-colors'

export function HistoryFilters({ filters, failedCount, categories, onChange }: Props) {
  const [text, setText] = useState(filters.text ?? '')
  const pushed = useRef(filters.text ?? '')

  // The URL changed from elsewhere (for example "Clear filters"): follow it.
  useEffect(() => {
    if ((filters.text ?? '') !== pushed.current) {
      pushed.current = filters.text ?? ''
      setText(pushed.current)
    }
  }, [filters.text])

  const latest = useRef({ filters, onChange })
  useEffect(() => {
    latest.current = { filters, onChange }
  })

  useEffect(() => {
    if (text === pushed.current) {
      return
    }
    const timer = window.setTimeout(() => {
      pushed.current = text
      latest.current.onChange({ ...latest.current.filters, text })
    }, debounceMs)
    return () => {
      window.clearTimeout(timer)
    }
  }, [text])

  const category = categoryOption(filters.category, categories)
  const known = categories.some((c) => c.name === category)

  const chips: { label: string; value: Filters['status'] }[] = [
    { label: 'All', value: undefined },
    { label: 'Completed', value: 'completed' },
    { label: failedCount > 0 ? `Failed (${String(failedCount)})` : 'Failed', value: 'failed' },
  ]

  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
      <div className="w-full sm:w-64">
        <Input
          type="search"
          value={text}
          onChange={(e) => {
            setText(e.target.value)
          }}
          placeholder="Filter by name"
          aria-label="Filter by name"
          className="h-8 text-small"
        />
      </div>
      <div role="group" aria-label="Status" className="flex gap-1.5">
        {chips.map((c) => {
          const active = filters.status === c.value
          return (
            <button
              key={c.label}
              type="button"
              aria-pressed={active}
              onClick={() => {
                onChange({ ...filters, status: c.value })
              }}
              className={cn(
                chip,
                active
                  ? 'border-frost bg-rise text-ink'
                  : 'border-hair text-mute hover:bg-rise hover:text-ink',
              )}
            >
              {c.label}
            </button>
          )
        })}
      </div>
      <div className="w-40">
        <Select
          value={category ?? ''}
          aria-label="Category"
          onChange={(e) => {
            onChange({ ...filters, category: e.target.value || undefined })
          }}
          className="h-8 text-small"
        >
          <option value="">All categories</option>
          {category !== undefined && !known && <option value={category}>{category}</option>}
          {categories.map((c) => (
            <option key={c.name} value={c.name}>
              {c.name}
            </option>
          ))}
        </Select>
      </div>
    </div>
  )
}
