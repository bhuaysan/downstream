// Connection tests for servers and indexers.

import type {
  IndexerCaps,
  IndexerInput,
  IndexerTestResult,
  ServerInput,
  ServerTestResult,
} from '../types'

export function checkServer(input: ServerInput): ServerTestResult {
  if (/bad/i.test(input.name) || /bad/i.test(input.host)) {
    return {
      ok: false,
      connections: null,
      error: 'login-rejected',
      message: `${input.host} rejected the username or password.`,
    }
  }
  if (/down|unreach/i.test(input.host)) {
    return {
      ok: false,
      connections: null,
      error: 'unreachable',
      message: `Could not reach ${input.host}:${String(input.port)}. Check the host name and port.`,
    }
  }
  const connections = Math.min(input.connections, 30)
  return {
    ok: true,
    connections,
    error: null,
    message: `Connected and logged in. ${String(connections)} connections available.`,
  }
}

const sub = (id: number, name: string) => ({ id, name })

export const standardCaps: IndexerCaps = {
  searchTypes: ['search', 'tv-search', 'movie-search'],
  categories: [
    {
      id: 2000,
      name: 'Movies',
      subcategories: [
        sub(2010, 'Foreign'),
        sub(2030, 'SD'),
        sub(2040, 'HD'),
        sub(2045, 'UHD'),
        sub(2050, 'BluRay'),
        sub(2070, 'Web-DL'),
      ],
    },
    {
      id: 3000,
      name: 'Audio',
      subcategories: [sub(3010, 'MP3'), sub(3030, 'Audiobook'), sub(3040, 'Lossless')],
    },
    {
      id: 5000,
      name: 'TV',
      subcategories: [
        sub(5020, 'Foreign'),
        sub(5030, 'SD'),
        sub(5040, 'HD'),
        sub(5045, 'UHD'),
        sub(5070, 'Anime'),
      ],
    },
    {
      id: 7000,
      name: 'Books',
      subcategories: [sub(7020, 'EBook'), sub(7030, 'Comics'), sub(7040, 'Magazines')],
    },
  ],
}

export function checkIndexer(input: IndexerInput): IndexerTestResult {
  if (/bad/i.test(input.url)) {
    return {
      ok: false,
      error: 'key-rejected',
      message: `${input.name} rejected the API key.`,
      caps: null,
    }
  }
  if (!/^https?:\/\//i.test(input.url)) {
    return {
      ok: false,
      error: 'unreachable',
      message: 'The address must start with http:// or https://.',
      caps: null,
    }
  }
  return {
    ok: true,
    error: null,
    message: 'Connected. The indexer supports search, TV and movie search.',
    caps: standardCaps,
  }
}
