// Settings operations on the in-memory state.

import { ApiError } from '../client'
import type {
  Category,
  CategoryInput,
  Indexer,
  IndexerInput,
  IndexerTestResult,
  PathInfo,
  Paths,
  PathsInput,
  Server,
  ServerInput,
  ServerTestResult,
  ToolStatus,
} from '../types'
import { checkIndexer, checkServer } from './checks'
import { emitJobs, newId, type MockContext } from './state'
import { emitStatus } from './status'

// 404 texts follow docs/api.md Conventions ("This server no longer
// exists."); Go answers a bare "not found" until M5 T3 (G4).
function notFound(what: string): ApiError {
  return new ApiError(404, `This ${what} no longer exists.`)
}

function badRequest(message: string): ApiError {
  return new ApiError(400, message)
}

// --- Servers -----------------------------------------------------------------

/** internal/api/servers.go validateServerInput: the first invalid field. */
function validateServer(input: ServerInput): void {
  const message =
    input.name === ''
      ? 'name must not be empty.'
      : input.host === ''
        ? 'host must not be empty.'
        : input.port < 1 || input.port > 65535
          ? 'port must be between 1 and 65535.'
          : input.connections < 1 || input.connections > 100
            ? 'connections must be between 1 and 100.'
            : input.priority < 0
              ? 'priority must not be negative.'
              : (input.quotaBytes ?? 0) < 0
                ? 'quotaBytes must not be negative.'
                : (input.quotaUsedBytes ?? 0) < 0
                  ? 'quotaUsedBytes must not be negative.'
                  : null
  if (message !== null) {
    throw badRequest(message)
  }
}

/** docs/block-accounts.md: the block is used up when nothing is left. */
export function quotaUsedUp(server: Pick<Server, 'quotaBytes' | 'quotaUsedBytes'>): boolean {
  return server.quotaBytes > 0 && server.quotaUsedBytes >= server.quotaBytes
}

function serverStatus(server: Server, input: ServerInput): Server['status'] {
  if (!input.enabled) {
    return 'disabled'
  }
  if (server.status === 'disabled') {
    return 'untested'
  }
  // The engine starts a used-up server again once something is left
  // (ReloadServers); its first login then saves "ok".
  if (server.status === 'quota-used-up' && !quotaUsedUp(server)) {
    return 'ok'
  }
  return server.status
}

export function createServer(ctx: MockContext, input: ServerInput): Server {
  validateServer(input)
  const { password, quotaBytes, quotaUsedBytes, ...rest } = input
  const server: Server = {
    ...rest,
    id: newId(ctx.state, 'srv'),
    hasPassword: password !== undefined && password !== '',
    status: input.enabled ? 'untested' : 'disabled',
    lastTestedAt: null,
    quotaBytes: quotaBytes ?? 0,
    quotaUsedBytes: quotaUsedBytes ?? 0,
    usage: { todayBytes: 0, monthBytes: 0, totalBytes: 0 },
  }
  ctx.state.servers.push(server)
  emitStatus(ctx)
  return { ...server }
}

export function updateServer(ctx: MockContext, id: string, input: ServerInput): Server {
  validateServer(input)
  const server = ctx.state.servers.find((s) => s.id === id)
  if (!server) {
    throw notFound('server')
  }
  const { password, quotaBytes, quotaUsedBytes, ...rest } = input
  Object.assign(server, rest, {
    hasPassword: password === undefined || password === '' ? server.hasPassword : true,
    quotaBytes: quotaBytes ?? server.quotaBytes,
    quotaUsedBytes: quotaUsedBytes ?? server.quotaUsedBytes,
  })
  server.status = serverStatus(server, input)
  emitStatus(ctx)
  return { ...server }
}

export function deleteServer(ctx: MockContext, id: string): void {
  if (!ctx.state.servers.some((s) => s.id === id)) {
    throw notFound('server')
  }
  ctx.state.servers = ctx.state.servers.filter((s) => s.id !== id)
  emitStatus(ctx)
}

export function testServer(
  ctx: MockContext,
  target: { id: string } | { input: ServerInput },
): ServerTestResult {
  if ('input' in target) {
    validateServer(target.input)
    return checkServer(target.input)
  }
  const server = ctx.state.servers.find((s) => s.id === target.id)
  if (!server) {
    throw notFound('server')
  }
  const result = checkServer(server)
  // internal/api/servers.go testServer: login-rejected is login-failed,
  // every other failure unreachable. A passing test does not start a
  // used-up block again (docs/api.md, Settings: block accounts).
  const failed = result.error === 'login-rejected' ? 'login-failed' : 'unreachable'
  const passed = quotaUsedUp(server) ? 'quota-used-up' : 'ok'
  server.status = server.enabled ? (result.ok ? passed : failed) : 'disabled'
  server.lastTestedAt = new Date().toISOString()
  emitStatus(ctx)
  return result
}

// --- Indexers ----------------------------------------------------------------

/**
 * internal/api/indexers.go decodeIndexerInput: trims name and URL, checks
 * the URL, and moves an apikey query parameter (any case) out of the URL.
 * The URL's key is used only when the input has no apiKey ("" counts as
 * none). Returns the cleaned URL and the key to store (undefined keeps
 * the stored one).
 */
function cleanIndexerInput(input: IndexerInput): {
  name: string
  url: string
  apiKey: string | undefined
} {
  const name = input.name.trim()
  if (name === '') {
    throw badRequest('name must not be empty.')
  }
  let url: URL
  try {
    url = new URL(input.url.trim())
  } catch {
    throw badRequest('url must be an http or https URL with a host.')
  }
  if ((url.protocol !== 'http:' && url.protocol !== 'https:') || url.hostname === '') {
    throw badRequest('url must be an http or https URL with a host.')
  }
  if (url.username !== '' || url.password !== '' || url.search.includes(';')) {
    throw badRequest(
      'url must not contain a user name, password or ";". Put the API key in its own field.',
    )
  }
  let apiKey = input.apiKey === '' ? undefined : input.apiKey
  // Go keeps the URL as typed unless it removes a key from it.
  let cleaned = input.url.trim()
  const query = url.search.replace(/^\?/, '')
  if (query !== '') {
    let urlKey: string | undefined
    const kept = query.split('&').filter((part) => {
      const [rawName = '', rawValue = ''] = part.split(/=(.*)/s)
      if (safeDecode(rawName).toLowerCase() !== 'apikey') {
        return true
      }
      urlKey ??= safeDecode(rawValue)
      return false
    })
    if (urlKey !== undefined) {
      url.search = kept.join('&')
      cleaned = url.toString()
      if (apiKey === undefined && urlKey !== '') {
        apiKey = urlKey
      }
    }
  }
  return { name, url: cleaned, apiKey }
}

function safeDecode(text: string): string {
  try {
    return decodeURIComponent(text.replace(/\+/g, ' '))
  } catch {
    return text
  }
}

export function createIndexer(ctx: MockContext, input: IndexerInput): Indexer {
  const clean = cleanIndexerInput(input)
  const indexer: Indexer = {
    id: newId(ctx.state, 'idx'),
    name: clean.name,
    url: clean.url,
    hasApiKey: clean.apiKey !== undefined,
    enabled: input.enabled,
    status: input.enabled ? 'untested' : 'disabled',
    lastSearchAt: null,
  }
  ctx.state.indexers.push(indexer)
  return { ...indexer }
}

export function updateIndexer(ctx: MockContext, id: string, input: IndexerInput): Indexer {
  const clean = cleanIndexerInput(input)
  const indexer = ctx.state.indexers.find((i) => i.id === id)
  if (!indexer) {
    throw notFound('indexer')
  }
  indexer.name = clean.name
  indexer.url = clean.url
  indexer.enabled = input.enabled
  indexer.hasApiKey = clean.apiKey === undefined ? indexer.hasApiKey : true
  indexer.status = !input.enabled
    ? 'disabled'
    : indexer.status === 'disabled'
      ? 'untested'
      : indexer.status
  return { ...indexer }
}

export function deleteIndexer(ctx: MockContext, id: string): void {
  if (!ctx.state.indexers.some((i) => i.id === id)) {
    throw notFound('indexer')
  }
  ctx.state.indexers = ctx.state.indexers.filter((i) => i.id !== id)
}

export function testIndexer(
  ctx: MockContext,
  target: { id: string } | { input: IndexerInput },
): IndexerTestResult {
  if ('input' in target) {
    const clean = cleanIndexerInput(target.input)
    return checkIndexer({ ...target.input, name: clean.name, url: clean.url })
  }
  const indexer = ctx.state.indexers.find((i) => i.id === target.id)
  if (!indexer) {
    throw notFound('indexer')
  }
  const result = checkIndexer(indexer)
  indexer.status = indexer.enabled
    ? result.ok
      ? 'ok'
      : result.error === 'key-rejected'
        ? 'key-rejected'
        : 'unreachable'
    : 'disabled'
  return result
}

// --- Categories and paths ----------------------------------------------------

const msgCategoryTaken = 'A category with this name already exists.'

/**
 * Go's filepath.IsLocal on Unix: not empty, not absolute, and no ".." that
 * leaves the folder after cleaning.
 */
function isLocalPath(path: string): boolean {
  if (path === '' || path.startsWith('/')) {
    return false
  }
  const stack: string[] = []
  for (const part of path.split('/')) {
    if (part === '..') {
      if (stack.length === 0) {
        return false
      }
      stack.pop()
    } else if (part !== '' && part !== '.') {
      stack.push(part)
    }
  }
  return true
}

/** internal/api/categories.go decodeCategoryInput. */
function cleanCategoryInput(input: CategoryInput): CategoryInput {
  const name = input.name.trim()
  if (name === '') {
    throw badRequest('name must not be empty.')
  }
  if (input.folder !== '' && !isLocalPath(input.folder)) {
    throw badRequest('folder must be a relative path inside the completed folder.')
  }
  return { ...input, name }
}

/** Names are unique regardless of case (internal/store checkCategoryName). */
function nameTaken(ctx: MockContext, name: string, exceptId: string | null): boolean {
  const lower = name.toLowerCase()
  return ctx.state.categories.some((c) => c.id !== exceptId && c.name.toLowerCase() === lower)
}

export function createCategory(ctx: MockContext, input: CategoryInput): Category {
  const clean = cleanCategoryInput(input)
  if (nameTaken(ctx, clean.name, null)) {
    throw new ApiError(409, msgCategoryTaken)
  }
  const category: Category = { ...clean, id: newId(ctx.state, 'cat'), isDefault: false }
  ctx.state.categories.push(category)
  return { ...category }
}

/** Moves queued jobs and history items from one category name to another. */
function moveJobs(ctx: MockContext, from: string, to: string): void {
  if (from === to) {
    return
  }
  const moved = ctx.state.jobs.filter((j) => j.category === from)
  for (const job of moved) {
    job.category = to
  }
  emitJobs(ctx, moved)
  for (const item of ctx.state.history.filter((h) => h.category === from)) {
    item.category = to
  }
}

export function updateCategory(ctx: MockContext, id: string, input: CategoryInput): Category {
  const clean = cleanCategoryInput(input)
  const category = ctx.state.categories.find((c) => c.id === id)
  if (!category) {
    throw notFound('category')
  }
  // The Default category keeps its name (internal/store UpdateCategory).
  const name = category.isDefault ? category.name : clean.name
  if (!category.isDefault && nameTaken(ctx, name, id)) {
    throw new ApiError(409, msgCategoryTaken)
  }
  const oldName = category.name
  Object.assign(category, clean, { name })
  moveJobs(ctx, oldName, name)
  return { ...category }
}

export function deleteCategory(ctx: MockContext, id: string): void {
  const category = ctx.state.categories.find((c) => c.id === id)
  if (!category) {
    throw notFound('category')
  }
  if (category.isDefault) {
    throw new ApiError(409, 'The Default category cannot be deleted.')
  }
  ctx.state.categories = ctx.state.categories.filter((c) => c.id !== id)
  const fallback = ctx.state.categories.find((c) => c.isDefault)?.name ?? 'Default'
  moveJobs(ctx, category.name, fallback)
}

/**
 * The category a job is added to or moved to (internal/api/queue.go
 * category): "" or undefined is the Default category, an unknown name is
 * 400. Matching ignores case, like the store's CategoryByName (COLLATE
 * NOCASE); the stored name is returned.
 */
export function resolveCategory(ctx: MockContext, name: string | undefined): string {
  if (name === undefined || name === '') {
    return ctx.state.categories.find((c) => c.isDefault)?.name ?? 'Default'
  }
  const lower = name.toLowerCase()
  const category = ctx.state.categories.find((c) => c.name.toLowerCase() === lower)
  if (!category) {
    throw badRequest(`Unknown category "${name}".`)
  }
  return category.name
}

/** Go filepath.Clean for an absolute path without ".." elements. */
function cleanPath(path: string): string {
  const parts = path.split('/').filter((p) => p !== '' && p !== '.')
  return `/${parts.join('/')}`
}

/** internal/engine/paths.go within: dir is inside parent. */
function within(dir: string, parent: string): boolean {
  return dir !== parent && dir.startsWith(parent === '/' ? '/' : `${parent}/`)
}

/**
 * internal/engine/paths.go validatePaths, with its texts. Answers the
 * cleaned paths; watch null or "" is off.
 */
function validatePaths(input: PathsInput): PathsInput {
  const check = (label: string, dir: string): string => {
    if (!dir.startsWith('/')) {
      throw badRequest(`The ${label} folder must be an absolute path, like /data/${label}.`)
    }
    if (dir.split('/').includes('..')) {
      throw badRequest(`The ${label} folder must not contain "..".`)
    }
    return cleanPath(dir)
  }
  const incomplete = check('incomplete', input.incomplete)
  const completed = check('completed', input.completed)
  const watch = input.watch === null || input.watch === '' ? null : check('watch', input.watch)
  if (incomplete === completed) {
    throw badRequest('The incomplete and completed folders must be different.')
  }
  if (within(incomplete, completed) || within(completed, incomplete)) {
    throw badRequest('The incomplete and completed folders must not be inside each other.')
  }
  return { incomplete, completed, watch }
}

/**
 * internal/api/paths.go putPaths: 400 for invalid paths first, then 409
 * when incomplete moves while any job is in the queue (Go checks the
 * engine queue, which holds every job that has not finished, paused ones
 * included).
 */
export function updatePaths(ctx: MockContext, raw: PathsInput): Paths {
  const input = validatePaths(raw)
  if (
    input.incomplete !== cleanPath(ctx.state.paths.incomplete.path) &&
    ctx.state.jobs.length > 0
  ) {
    throw new ApiError(
      409,
      'Finish or remove the jobs in the queue before you move the incomplete folder.',
    )
  }
  const info = (path: string): PathInfo => ({
    path,
    freeBytes: ctx.state.freeBytes,
    writable: true,
  })
  ctx.state.paths = {
    incomplete: info(input.incomplete),
    completed: info(input.completed),
    watch: input.watch === null || input.watch === '' ? null : info(input.watch),
  }
  emitStatus(ctx)
  return structuredClone(ctx.state.paths)
}

// --- Tools -----------------------------------------------------------------

/** What the daemon reports for its tools: all found, as on a typical install. */
export const tools: ToolStatus[] = [
  {
    name: 'par2',
    available: true,
    path: '/usr/bin/par2',
    version: 'par2cmdline version 1.1.1',
    message: null,
  },
  {
    name: 'unrar',
    available: true,
    path: '/usr/bin/unrar',
    version: 'UNRAR 7.23 freeware',
    message: null,
  },
  { name: '7z', available: true, path: '/usr/bin/7z', version: '7-Zip 26.04 (x64)', message: null },
]
