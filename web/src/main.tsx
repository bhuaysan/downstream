import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'

import './index.css'
import type { ApiClient } from './api/ApiClient'
import { ApiProvider } from './api/ApiProvider'
import { createAuthStore, isUnauthorized } from './api/auth'
import { ApiError } from './api/client'
import { createRealClient } from './api/realClient'
import { ToastProvider } from './components/ui/ToastProvider'
import { applyThemePreference, readThemePreference } from './lib/theme'
import { router } from './router'

applyThemePreference(readThemePreference())

const auth = createAuthStore()

const onError = (err: unknown) => {
  if (isUnauthorized(err)) {
    auth.set('out')
  }
}

function isClientError(err: unknown): boolean {
  return err instanceof ApiError && err.status >= 400 && err.status < 500
}

const queryClient = new QueryClient({
  queryCache: new QueryCache({ onError }),
  mutationCache: new MutationCache({ onError }),
  defaultOptions: {
    queries: {
      // A 4xx answer (401, 404, 409, ...) will not fix itself on a retry.
      // Network errors (status 0) and 5xx keep TanStack's default of 3 retries.
      retry: (failureCount, err) => !isClientError(err) && failureCount < 3,
    },
  },
})

async function pickClient(): Promise<ApiClient> {
  if (import.meta.env.VITE_API_MOCK === '1') {
    const { createMockClient } = await import('./api/mock/client')
    return createMockClient()
  }
  return createRealClient({
    onUnauthorized: () => {
      auth.set('out')
    },
  })
}

async function start() {
  const root = document.getElementById('root')
  if (!root) {
    throw new Error('index.html has no #root element')
  }
  const client = await pickClient()

  createRoot(root).render(
    <StrictMode>
      <ApiProvider client={client} auth={auth}>
        <QueryClientProvider client={queryClient}>
          <ToastProvider>
            <RouterProvider router={router} />
          </ToastProvider>
        </QueryClientProvider>
      </ApiProvider>
    </StrictMode>,
  )
}

void start()
