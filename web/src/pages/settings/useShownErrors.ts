import { useState } from 'react'

/**
 * Validation messages appear next to a field once it has been left (blur) or
 * after the first submit, never while the user is still typing the first time.
 */
export function useShownErrors<K extends string>(errors: Partial<Record<K, string>>) {
  const [touched, setTouched] = useState<ReadonlySet<K>>(new Set())
  const [all, setAll] = useState(false)
  return {
    error: (key: K): string | undefined => (all || touched.has(key) ? errors[key] : undefined),
    touch: (key: K) => {
      setTouched((s) => new Set(s).add(key))
    },
    /** Shows every message; returns true when the form is valid. */
    submit: (): boolean => {
      setAll(true)
      return Object.keys(errors).length === 0
    },
  }
}
