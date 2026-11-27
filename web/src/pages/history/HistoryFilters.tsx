import { useEffect, useId, useRef, useState } from 'react'

import type { Category } from '../../api/types'
import { Chip } from '../../components/ui/Chip'
import { Radio } from '../../components/ui/Choice'
import { Input } from '../../components/ui/Field'
import { categoryOption, type HistoryFilters as Filters } from './historyParams'

interface Props {
  filters: Filters
  failedCount: number
  categories: Category[]
  onChange: (next: Filters) => void
}

const debounceMs = 250

const statuses: { label: string; value: Filters['status'] }[] = [
  { label: 'All', value: undefined },
  { label: 'Completed', value: 'completed' },
  { label: 'Failed', value: 'failed' },
]

const legend = 'mb-1 h-[22px] text-label font-medium text-mute'

/** The filter column beside the list: status, category and a name filter. */
export function HistoryFilters({ filters, failedCount, categories, onChange }: Props) {
  const nameId = useId()
  const [text, setText] = useNameFilter(filters, onChange)
  const category = categoryOption(filters.category, categories)
  const known = categories.some((c) => c.name === category)
  const categoryNames = [
    ...(category !== undefined && !known ? [category] : []),
    ...categories.map((c) => c.name),
  ]

  return (
    <>
      <h2 className="mb-4 flex min-h-10 items-center text-title">Filters</h2>
      <fieldset className="mb-4 min-w-0">
        <legend className={legend}>Status</legend>
        {statuses.map((s) => (
          <Radio
            key={s.label}
            name="history-status"
            label={s.label}
            count={s.value === 'failed' && failedCount > 0 ? failedCount : undefined}
            checked={filters.status === s.value}
            onChange={() => {
              onChange({ ...filters, status: s.value })
            }}
          />
        ))}
      </fieldset>
      <fieldset className="mb-4 min-w-0">
        <legend className={legend}>Category</legend>
        <Radio
          name="history-category"
          label="All"
          checked={category === undefined}
          onChange={() => {
            onChange({ ...filters, category: undefined })
          }}
        />
        {categoryNames.map((name) => (
          <Radio
            key={name}
            name="history-category"
            label={name}
            checked={category === name}
            onChange={() => {
              onChange({ ...filters, category: name })
            }}
          />
        ))}
      </fieldset>
      <div className="min-w-0">
        <label htmlFor={nameId} className={`${legend} block`}>
          Name contains
        </label>
        <Input
          id={nameId}
          type="search"
          value={text}
          onChange={(e) => {
            setText(e.target.value)
          }}
          placeholder="Filter by name"
          autoComplete="off"
        />
      </div>
    </>
  )
}

/** The status filter as chips, for the phone, where the filter column is hidden. */
export function StatusChips({ filters, failedCount, onChange }: Omit<Props, 'categories'>) {
  return (
    <div role="group" aria-label="Status" className="mb-3 flex flex-wrap gap-2 min-[760px]:hidden">
      {statuses.map((s) => (
        <Chip
          key={s.label}
          pressed={filters.status === s.value}
          onClick={() => {
            onChange({ ...filters, status: s.value })
          }}
        >
          {s.value === 'failed' && failedCount > 0 ? `Failed (${String(failedCount)})` : s.label}
        </Chip>
      ))}
    </div>
  )
}

/**
 * The name field's own text, pushed into the URL after a short pause so
 * each key does not start a request. A URL change from elsewhere (for
 * example "Show all entries") replaces the text.
 */
function useNameFilter(filters: Filters, onChange: (next: Filters) => void) {
  const [text, setText] = useState(filters.text ?? '')
  const pushed = useRef(filters.text ?? '')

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

  return [text, setText] as const
}
