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
import { newId, type MockContext } from './state'
import { emitStatus } from './status'

function notFound(what: string): ApiError {
  return new ApiError(404, `This ${what} no longer exists.`)
}

// --- Servers -----------------------------------------------------------------

function serverStatus(server: Server, input: ServerInput): Server['status'] {
  if (!input.enabled) {
    return 'disabled'
  }
  return server.status === 'disabled' ? 'untested' : server.status
}

export function createServer(ctx: MockContext, input: ServerInput): Server {
  const { password, ...rest } = input
  const server: Server = {
    ...rest,
    id: newId(ctx.state, 'srv'),
    hasPassword: password !== undefined && password !== '',
    status: input.enabled ? 'untested' : 'disabled',
    lastTestedAt: null,
  }
  ctx.state.servers.push(server)
  emitStatus(ctx)
  return { ...server }
}

export function updateServer(ctx: MockContext, id: string, input: ServerInput): Server {
  const server = ctx.state.servers.find((s) => s.id === id)
  if (!server) {
    throw notFound('server')
  }
  const { password, ...rest } = input
  Object.assign(server, rest, {
    hasPassword: password === undefined || password === '' ? server.hasPassword : true,
    status: serverStatus(server, input),
  })
  emitStatus(ctx)
  return { ...server }
}

export function deleteServer(ctx: MockContext, id: string): void {
  ctx.state.servers = ctx.state.servers.filter((s) => s.id !== id)
  emitStatus(ctx)
}

export function testServer(
  ctx: MockContext,
  target: { id: string } | { input: ServerInput },
): ServerTestResult {
  if ('input' in target) {
    return checkServer(target.input)
  }
  const server = ctx.state.servers.find((s) => s.id === target.id)
  if (!server) {
    throw notFound('server')
  }
  const result = checkServer(server)
  const failed = result.error === 'login-rejected' ? 'login-failed' : 'unreachable'
  server.status = server.enabled ? (result.ok ? 'ok' : failed) : 'disabled'
  server.lastTestedAt = new Date().toISOString()
  emitStatus(ctx)
  return result
}

// --- Indexers ----------------------------------------------------------------

export function createIndexer(ctx: MockContext, input: IndexerInput): Indexer {
  const indexer: Indexer = {
    id: newId(ctx.state, 'idx'),
    name: input.name,
    url: input.url,
    hasApiKey: input.apiKey !== undefined && input.apiKey !== '',
    enabled: input.enabled,
    status: input.enabled ? 'untested' : 'disabled',
    lastSearchAt: null,
  }
  ctx.state.indexers.push(indexer)
  return { ...indexer }
}

export function updateIndexer(ctx: MockContext, id: string, input: IndexerInput): Indexer {
  const indexer = ctx.state.indexers.find((i) => i.id === id)
  if (!indexer) {
    throw notFound('indexer')
  }
  indexer.name = input.name
  indexer.url = input.url
  indexer.enabled = input.enabled
  indexer.hasApiKey = input.apiKey === undefined || input.apiKey === '' ? indexer.hasApiKey : true
  indexer.status = !input.enabled
    ? 'disabled'
    : indexer.status === 'disabled'
      ? 'untested'
      : indexer.status
  return { ...indexer }
}

export function deleteIndexer(ctx: MockContext, id: string): void {
  ctx.state.indexers = ctx.state.indexers.filter((i) => i.id !== id)
}

export function testIndexer(
  ctx: MockContext,
  target: { id: string } | { input: IndexerInput },
): IndexerTestResult {
  if ('input' in target) {
    return checkIndexer(target.input)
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

export function createCategory(ctx: MockContext, input: CategoryInput): Category {
  const category: Category = { ...input, id: newId(ctx.state, 'cat'), isDefault: false }
  ctx.state.categories.push(category)
  return { ...category }
}

function moveJobs(ctx: MockContext, from: string, to: string): void {
  for (const job of ctx.state.jobs.filter((j) => j.category === from)) {
    job.category = to
    ctx.emit({ type: 'job.updated', data: { ...job } })
  }
}

export function updateCategory(ctx: MockContext, id: string, input: CategoryInput): Category {
  const category = ctx.state.categories.find((c) => c.id === id)
  if (!category) {
    throw notFound('category')
  }
  const oldName = category.name
  Object.assign(category, input, { name: category.isDefault ? oldName : input.name })
  moveJobs(ctx, oldName, category.name)
  return { ...category }
}

export function deleteCategory(ctx: MockContext, id: string): void {
  const category = ctx.state.categories.find((c) => c.id === id)
  if (!category) {
    throw notFound('category')
  }
  if (category.isDefault) {
    throw new ApiError(409, "The Default category can't be deleted.")
  }
  ctx.state.categories = ctx.state.categories.filter((c) => c.id !== id)
  moveJobs(ctx, category.name, 'Default')
}

export function updatePaths(ctx: MockContext, input: PathsInput): Paths {
  const info = (path: string): PathInfo => ({
    path,
    freeBytes: ctx.state.freeBytes,
    writable: path.startsWith('/'),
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
