import { useState } from 'react'

/**
 * The last test of a form, kept only while the fields that decide its
 * outcome (`key`) are unchanged. `error` is a test that could not run at
 * all (a non-2xx answer such as a 400 for invalid input).
 */
export function useTested<R>(key: string) {
  const [state, setState] = useState<{
    key: string
    result: R | null
    error: string | null
  } | null>(null)
  const current = state?.key === key ? state : null
  return {
    result: current?.result ?? null,
    error: current?.error ?? null,
    passed: (result: R) => {
      setState({ key, result, error: null })
    },
    failed: (e: Error) => {
      setState({ key, result: null, error: e.message })
    },
  }
}
