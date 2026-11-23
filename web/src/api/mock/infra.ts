// Servers, indexers, categories and paths for the mock.

import type { Category, Indexer, Paths, Server } from '../types'
import { GB } from './rng'

const iso = (msAgo: number) => new Date(Date.now() - msAgo).toISOString()
const MIN = 60_000

export function createServers(): Server[] {
  return [
    {
      id: 'srv-eweka',
      name: 'Eweka',
      host: 'news.eweka.nl',
      port: 563,
      tls: true,
      username: 'ds_4821',
      hasPassword: true,
      connections: 20,
      priority: 0,
      enabled: true,
      status: 'ok',
      lastTestedAt: iso(26 * MIN),
    },
    {
      id: 'srv-blocknews',
      name: 'Blocknews',
      host: 'usnews.blocknews.net',
      port: 563,
      tls: true,
      username: 'bn_70215',
      hasPassword: true,
      connections: 8,
      priority: 1,
      enabled: true,
      status: 'ok',
      lastTestedAt: iso(26 * MIN),
    },
    {
      id: 'srv-farm',
      name: 'Usenet.Farm',
      host: 'news.usenet.farm',
      port: 563,
      tls: true,
      username: 'farm_ben',
      hasPassword: true,
      connections: 10,
      priority: 2,
      enabled: false,
      status: 'disabled',
      lastTestedAt: iso(9 * 24 * 60 * MIN),
    },
  ]
}

export function createIndexers(): Indexer[] {
  const base = { hasApiKey: true, enabled: true }
  return [
    {
      ...base,
      id: 'idx-altitude',
      name: 'Altitude',
      url: 'https://api.altitude.example',
      status: 'ok',
      lastSearchAt: iso(4 * MIN),
    },
    {
      ...base,
      id: 'idx-kestrel',
      name: 'Kestrel',
      url: 'https://kestrel.example/api',
      status: 'ok',
      lastSearchAt: iso(4 * MIN),
    },
    {
      ...base,
      id: 'idx-nordlicht',
      name: 'Nordlicht',
      url: 'https://nordlicht.example',
      status: 'ok',
      lastSearchAt: iso(4 * MIN),
    },
    {
      ...base,
      id: 'idx-brackwater',
      name: 'Brackwater',
      url: 'https://brackwater.example/api',
      status: 'unreachable',
      lastSearchAt: iso(40 * MIN),
    },
  ]
}

export function createCategories(): Category[] {
  const base = { postProcess: true, isDefault: false }
  return [
    {
      ...base,
      id: 'cat-default',
      name: 'Default',
      folder: 'Default',
      indexerCategories: [],
      isDefault: true,
    },
    { ...base, id: 'cat-tv', name: 'TV', folder: 'TV', indexerCategories: [5000, 5030, 5040] },
    {
      ...base,
      id: 'cat-movies',
      name: 'Movies',
      folder: 'Movies',
      indexerCategories: [2000, 2040, 2045, 2050],
    },
    {
      ...base,
      id: 'cat-music',
      name: 'Music',
      folder: 'Music',
      indexerCategories: [3000, 3010, 3040],
    },
    {
      ...base,
      id: 'cat-books',
      name: 'Books',
      folder: 'Books',
      indexerCategories: [7000, 7020],
      postProcess: false,
    },
  ]
}

export function createPaths(freeBytes: number): Paths {
  const info = (path: string) => ({ path, freeBytes, writable: true })
  return {
    incomplete: info('/downloads/incomplete'),
    completed: info('/downloads/complete'),
    watch: info('/downloads/watch'),
  }
}

export const initialFreeBytes = 412 * GB
