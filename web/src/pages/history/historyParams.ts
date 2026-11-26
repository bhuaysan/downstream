import type { Category, HistoryQuery } from '../../api/types'
import { unquote } from '../../lib/urlParams'

/** The History filters as they live in the URL: ?status=failed&category=TV&text=... */
export interface HistoryFilters {
  status?: 'completed' | 'failed'
  category?: string
  text?: string
}

export function parseHistoryFilters(searchStr: string): HistoryFilters {
  const params = new URLSearchParams(searchStr)
  const status = params.get('status')
  const category = unquote(params.get('category'))
  const text = unquote(params.get('text'))
  return {
    status: status === 'completed' || status === 'failed' ? status : undefined,
    category: category ? category : undefined,
    text: text?.trim() ? text : undefined,
  }
}

/** The router's search object for a navigation; empty filters are left out. */
export function historySearch(filters: HistoryFilters): HistoryFilters {
  return {
    status: filters.status,
    category: filters.category || undefined,
    text: filters.text?.trim() ? filters.text : undefined,
  }
}

export function hasFilters(filters: HistoryFilters): boolean {
  return Boolean(filters.status ?? filters.category ?? filters.text)
}

/** Which filters are active, in words, for the "no matches" message. */
export function describeFilters(filters: HistoryFilters): string {
  const parts: string[] = []
  if (filters.text) {
    parts.push(`the text "${filters.text}"`)
  }
  if (filters.status) {
    parts.push(`the status ${filters.status === 'failed' ? 'Failed' : 'Completed'}`)
  }
  if (filters.category) {
    parts.push(`the category ${filters.category}`)
  }
  return parts.join(', ')
}

export function toQuery(filters: HistoryFilters): Omit<HistoryQuery, 'cursor'> {
  return { status: filters.status, category: filters.category, text: filters.text }
}

/**
 * The category option a URL value stands for. The daemon matches categories
 * ignoring case, so ?category=tv selects "TV"; an unknown value stays as is.
 */
export function categoryOption(
  category: string | undefined,
  categories: Category[],
): string | undefined {
  if (category === undefined) {
    return undefined
  }
  const wanted = category.toLowerCase()
  return categories.find((c) => c.name.toLowerCase() === wanted)?.name ?? category
}
