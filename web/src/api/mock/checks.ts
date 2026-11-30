// Connection tests for servers and indexers.

import type {
  IndexerCaps,
  IndexerInput,
  IndexerTestResult,
  ServerInput,
  ServerTestResult,
} from '../types'

// Texts from internal/api/servers.go (testConnection, describeConnectionError).
// Trigger words in the host or name pick an outcome: "bad" (login rejected),
// "tls", "busy" (too many connections), "down"/"unreach" (unreachable),
// "partial" (only some connections open).
export function checkServer(input: ServerInput): ServerTestResult {
  const fail = (
    error: NonNullable<ServerTestResult['error']>,
    message: string,
  ): ServerTestResult => ({
    ok: false,
    connections: null,
    error,
    message,
  })
  const text = `${input.name} ${input.host}`
  if (/bad/i.test(text)) {
    // docs/api.md, Settings: a server with a block gets the top-up hint.
    const hint =
      (input.quotaBytes ?? 0) > 0
        ? ' If the block is used up, top it up and update the amount in Settings.'
        : ''
    return fail('login-rejected', `The server rejected the username or password.${hint}`)
  }
  if (/busy/i.test(text)) {
    return fail(
      'too-many-connections',
      'The server has no free connection for this account. Close other news readers and try again.',
    )
  }
  if (/tls/i.test(input.host)) {
    return fail(
      'tls',
      `The secure connection to ${input.host} failed. Check the port, and that the server's certificate is valid.`,
    )
  }
  if (/down|unreach/i.test(input.host)) {
    return fail(
      'unreachable',
      `Could not connect to ${input.host} on port ${String(input.port)}. Check the host and port.`,
    )
  }
  const opened = /partial/i.test(text)
    ? Math.max(1, Math.ceil(input.connections * 0.75) - 1)
    : input.connections
  const message =
    opened < input.connections
      ? `Connected and logged in, but only ${String(opened)} of ${String(input.connections)} connections opened.`
      : `Connected and logged in with ${String(opened)} ${opened === 1 ? 'connection' : 'connections'}.`
  return { ok: true, connections: opened, error: null, message }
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

// Texts from internal/api/indexers.go (indexerTestResult,
// describeIndexerError). Trigger words in the URL: "bad" (key rejected),
// "html"/"notnewznab" (not Newznab), "down"/"unreach" (unreachable).
export function checkIndexer(input: IndexerInput): IndexerTestResult {
  const fail = (
    error: NonNullable<IndexerTestResult['error']>,
    message: string,
  ): IndexerTestResult => ({
    ok: false,
    error,
    message,
    caps: null,
  })
  if (/bad/i.test(input.url)) {
    return fail('key-rejected', `${input.name} rejected the API key.`)
  }
  if (/html|notnewznab/i.test(input.url)) {
    return fail(
      'not-newznab',
      `${input.name} did not answer like a Newznab indexer. Check the URL.`,
    )
  }
  if (/down|unreach/i.test(input.url)) {
    return fail('unreachable', `Could not reach ${input.name}.`)
  }
  return { ok: true, error: null, message: `Connected to ${input.name}.`, caps: standardCaps }
}
