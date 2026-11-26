import { createContext } from 'react'

import type { ApiClient } from './ApiClient'
import type { AuthStore } from './auth'

export const ApiContext = createContext<ApiClient | null>(null)
export const AuthContext = createContext<AuthStore | null>(null)
