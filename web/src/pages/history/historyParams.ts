import type { HistoryQuery } from '../../api/types'

/** The History filters as they live in the URL: ?status=failed&category=TV&text=... */
export interface HistoryFilters {
  status?: 'completed' | 'failed'
  category?: string
  text?: string
}

/** The router writes strings that look like numbers or JSON in quotes. */
function unquote(value: string | null): string | null {
  if (value?.startsWith('"') !== true) {
    return value
  }
  try {
    const parsed: unknown = JSON.parse(value)
    return typeof parsed === 'string' ? parsed : value
  } catch {
    return value
  }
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
