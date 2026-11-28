import { useContext, useSyncExternalStore } from 'react'

import { ApiError } from './client'
import { AuthContext } from './apiContext'

/**
 * 'checking' until GET /api/auth and GET /api/session have answered. 'setup'
 * is a fresh install: the first-run setup runs without a login, and its first
 * step moves the state to 'in'.
 */
export type AuthState = 'checking' | 'in' | 'out' | 'setup'

export interface AuthStore {
  get: () => AuthState
  subscribe: (fn: () => void) => () => void
  set: (state: AuthState) => void
}

export function createAuthStore(): AuthStore {
  let state: AuthState = 'checking'
  const listeners = new Set<() => void>()
  return {
    get: () => state,
    subscribe(fn) {
      listeners.add(fn)
      return () => {
        listeners.delete(fn)
      }
    },
    set(next) {
      if (next === state) {
        return
      }
      state = next
      for (const fn of listeners) {
        fn()
      }
    },
  }
}

export function isUnauthorized(err: unknown): boolean {
  return err instanceof ApiError && err.status === 401
}

export function useAuthStore(): AuthStore {
  const store = useContext(AuthContext)
  if (!store) {
    throw new Error('useAuthStore must be used inside <ApiProvider>')
  }
  return store
}

export function useAuth(): AuthState {
  const store = useAuthStore()
  return useSyncExternalStore(store.subscribe, store.get)
}
