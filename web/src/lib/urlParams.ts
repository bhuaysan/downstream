// Helpers for reading URL search params the router wrote.

/** The router writes strings that look like numbers or JSON in quotes. */
export function unquote(value: string | null): string | null {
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
