import type { Indexer, IndexerCaps, IndexerInput, IndexerTestResult } from '../../api/types'

export interface IndexerDraft {
  name: string
  url: string
  apiKey: string
  enabled: boolean
}

export type IndexerField = 'name' | 'url' | 'apiKey'

export function draftFromIndexer(i: Indexer | null): IndexerDraft {
  return { name: i?.name ?? '', url: i?.url ?? '', apiKey: '', enabled: i?.enabled ?? true }
}

/**
 * A pasted URL like https://host/api?t=search&apikey=abc is split into the
 * plain URL and the key. Returns null when the text has no non-empty apikey.
 */
export function splitApiKey(text: string): { url: string; apiKey: string } | null {
  const match = /^([^?#]*)(?:\?([^#]*))?(#.*)?$/.exec(text.trim())
  const base = match?.[1]
  const query = match?.[2]
  if (base === undefined || query === undefined) {
    return null
  }
  const parts = query.split('&')
  const keyPart = parts.find((p) => /^apikey=./i.test(p))
  if (keyPart === undefined) {
    return null
  }
  const raw = keyPart.slice(keyPart.indexOf('=') + 1)
  const rest = parts.filter((p) => p !== keyPart && p !== '').join('&')
  return { url: `${base}${rest ? `?${rest}` : ''}${match?.[3] ?? ''}`, apiKey: decodeKey(raw) }
}

function decodeKey(raw: string): string {
  try {
    return decodeURIComponent(raw)
  } catch {
    // Not valid percent-encoding: keep the text as pasted.
    return raw
  }
}

/**
 * A key typed into the URL is moved to the key field before validating or
 * saving, so it is never stored as part of the address. Enter submits the
 * form without a blur, so this cannot rely on the field's own split.
 */
function withKeyFromUrl(d: IndexerDraft): IndexerDraft {
  const parts = splitApiKey(d.url)
  return parts ? { ...d, url: parts.url, apiKey: d.apiKey.trim() || parts.apiKey } : d
}

export function validateIndexer(draft: IndexerDraft, hasKey: boolean) {
  const d = withKeyFromUrl(draft)
  const errors: Partial<Record<IndexerField, string>> = {}
  if (d.name.trim() === '') {
    errors.name = 'Give the indexer a name.'
  }
  const url = d.url.trim()
  if (url === '') {
    errors.url = 'Enter the indexer address, like https://indexer.example/api.'
  } else if (!/^https?:\/\/[^\s/]+/i.test(url)) {
    errors.url = 'The address must start with http:// or https://.'
  }
  if (d.apiKey.trim() === '' && !hasKey) {
    errors.apiKey = 'Enter the API key from your indexer account.'
  }
  return errors
}

export function indexerInput(draft: IndexerDraft): IndexerInput {
  const d = withKeyFromUrl(draft)
  return {
    name: d.name.trim(),
    url: d.url.trim(),
    ...(d.apiKey.trim() !== '' && { apiKey: d.apiKey.trim() }),
    enabled: d.enabled,
  }
}

/** The host of an indexer address, for lists. The path and the key stay out. */
export function hostOf(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return url.replace(/[?#].*$/, '')
  }
}

/** Number of categories including subcategories. */
export function categoryCount(caps: IndexerCaps): number {
  return caps.categories.reduce((n, c) => n + 1 + c.subcategories.length, 0)
}

export const searchTypeLabels = {
  search: 'Search',
  'tv-search': 'TV search',
  'movie-search': 'Movie search',
} as const

/** "Supports TV and movie search, 42 categories" */
export function capsSummary(caps: IndexerCaps): string {
  const kinds = [
    ...(caps.searchTypes.includes('tv-search') ? ['TV'] : []),
    ...(caps.searchTypes.includes('movie-search') ? ['movie'] : []),
  ]
  const search = kinds.length > 0 ? `${kinds.join(' and ')} search` : 'basic search'
  const n = categoryCount(caps)
  return `Supports ${search}, ${String(n)} ${n === 1 ? 'category' : 'categories'}`
}

export function indexerTestText(r: IndexerTestResult, name: string): string {
  switch (r.error) {
    case 'key-rejected':
      return `${name || 'The indexer'} rejected the API key. Check the key in your indexer account.`
    case 'unreachable':
      return "Can't reach the indexer. Check the address, and that the indexer is online."
    case 'not-newznab':
      return 'The address answers, but not like a Newznab indexer. Check that it points to the API, often ending in /api.'
    case null:
      return r.message
  }
}
