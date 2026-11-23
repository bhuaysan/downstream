import { useRouterState } from '@tanstack/react-router'
import type { JSX } from 'react'

import { unquote } from '../../lib/urlParams'
import { parseSearchParams } from './searchParams'
import { SearchPage } from './SearchPage'

// Reads the search page's URL state. It parses the raw query string rather
// than using the typed route API, whose types loop back through the router.
export function SearchRoute(): JSX.Element {
  const searchStr = useRouterState({ select: (s) => s.location.searchStr })
  const params = new URLSearchParams(searchStr)
  const { q, sort } = parseSearchParams({
    q: unquote(params.get('q')),
    sort: unquote(params.get('sort')),
  })
  return <SearchPage q={q ?? ''} sort={sort ?? 'relevance'} />
}
