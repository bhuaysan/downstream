import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'

import './index.css'
import type { ApiClient } from './api/ApiClient'
import { ApiProvider } from './api/ApiProvider'
import { createRealClient } from './api/realClient'
import { ToastProvider } from './components/ui/ToastProvider'
import { applyThemePreference, readThemePreference } from './lib/theme'
import { router } from './router'

applyThemePreference(readThemePreference())

const queryClient = new QueryClient()

async function pickClient(): Promise<ApiClient> {
  if (import.meta.env.VITE_API_MOCK === '1') {
    const { createMockClient } = await import('./api/mock/client')
    return createMockClient()
  }
  return createRealClient()
}

async function start() {
  const root = document.getElementById('root')
  if (!root) {
    throw new Error('index.html has no #root element')
  }
  const client = await pickClient()

  createRoot(root).render(
    <StrictMode>
      <ApiProvider client={client}>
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
