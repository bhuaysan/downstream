import type { SearchSort } from '../../api/types'

export interface SearchParams {
  q?: string
  sort?: SearchSort
}

const sorts: readonly SearchSort[] = ['relevance', 'age', 'size', 'grabs']

/** Validates the search page's URL state; unknown values are dropped. */
export function parseSearchParams(raw: Record<string, unknown>): SearchParams {
  const q = typeof raw.q === 'string' && raw.q.trim() !== '' ? raw.q : undefined
  const sort = sorts.find((s) => s === raw.sort)
  return { q, sort }
}
