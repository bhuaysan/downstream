// Thin fetch helpers for the daemon's REST API. All server state is read
// through TanStack Query hooks built on top of the ApiClient interface.

export class ApiError extends Error {
  readonly status: number

  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

/** Shown when the daemon does not answer at all (status 0). */
export const unreachableMessage = "Can't reach Downstream."

function isAbort(err: unknown, signal?: AbortSignal): boolean {
  return signal?.aborted === true || (err instanceof DOMException && err.name === 'AbortError')
}

type Params = Record<string, string | number | boolean | undefined>

export function withQuery(path: string, params: Params): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') {
      search.set(key, String(value))
    }
  }
  const text = search.toString()
  return text === '' ? path : `${path}?${text}`
}

async function request<T>(
  method: string,
  path: string,
  body?: BodyInit,
  headers?: Record<string, string>,
  signal?: AbortSignal,
): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      body,
      signal,
      credentials: 'same-origin',
      headers: { Accept: 'application/json', ...headers },
    })
  } catch (err) {
    if (isAbort(err, signal)) {
      throw err
    }
    throw new ApiError(0, unreachableMessage)
  }
  if (!res.ok) {
    const message = await errorMessage(res)
    // A proxy in front of a stopped daemon answers 502/503/504 without the
    // daemon's JSON error; treat that like a network failure.
    if ((res.status === 502 || res.status === 503 || res.status === 504) && message === null) {
      throw new ApiError(0, unreachableMessage)
    }
    throw new ApiError(res.status, message ?? `${String(res.status)} ${res.statusText}`)
  }
  const text = await res.text()
  // The single place where the response is trusted to match the wire type.
  return (text === '' ? undefined : JSON.parse(text)) as T
}

function json(value: unknown): { body: string; headers: Record<string, string> } {
  return { body: JSON.stringify(value), headers: { 'Content-Type': 'application/json' } }
}

export function apiGet<T>(path: string, signal?: AbortSignal): Promise<T> {
  return request<T>('GET', path, undefined, undefined, signal)
}

export function apiPost<T>(path: string, value?: unknown): Promise<T> {
  if (value === undefined) {
    return request<T>('POST', path)
  }
  const { body, headers } = json(value)
  return request<T>('POST', path, body, headers)
}

export function apiPatch<T>(path: string, value: unknown): Promise<T> {
  const { body, headers } = json(value)
  return request<T>('PATCH', path, body, headers)
}

export function apiPut<T>(path: string, value: unknown): Promise<T> {
  const { body, headers } = json(value)
  return request<T>('PUT', path, body, headers)
}

export function apiDelete(path: string): Promise<void> {
  return request<undefined>('DELETE', path)
}

/** The browser sets the multipart boundary itself, so no Content-Type here. */
export function apiPostForm<T>(path: string, form: FormData): Promise<T> {
  return request<T>('POST', path, form)
}

/** The daemon's JSON `error`, or null when the body has none. */
async function errorMessage(res: Response): Promise<string | null> {
  try {
    const body = (await res.json()) as { error?: unknown }
    if (typeof body.error === 'string') {
      return body.error
    }
  } catch {
    // Not JSON (for example a proxy error page); fall back to the status text.
  }
  return null
}
