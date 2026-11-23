import { useCallback, useState } from 'react'

// The theme follows the system unless the user picks one. The choice is a
// per-browser convenience, so it lives in localStorage; when storage is
// unavailable the UI still works and simply follows the system.

export type ThemePreference = 'system' | 'light' | 'dark'

const storageKey = 'downstream.theme'

export function readThemePreference(): ThemePreference {
  try {
    const value = localStorage.getItem(storageKey)
    if (value === 'light' || value === 'dark') {
      return value
    }
  } catch {
    // Storage blocked (private mode, sandboxed preview): fall back to system.
  }
  return 'system'
}

export function applyThemePreference(pref: ThemePreference) {
  const root = document.documentElement
  if (pref === 'system') {
    delete root.dataset.theme
  } else {
    root.dataset.theme = pref
  }
}

export function useThemePreference() {
  const [pref, setPref] = useState<ThemePreference>(readThemePreference)

  const update = useCallback((next: ThemePreference) => {
    setPref(next)
    applyThemePreference(next)
    try {
      if (next === 'system') {
        localStorage.removeItem(storageKey)
      } else {
        localStorage.setItem(storageKey, next)
      }
    } catch {
      // Storage blocked: the choice holds for this page load only.
    }
  }, [])

  return [pref, update] as const
}
