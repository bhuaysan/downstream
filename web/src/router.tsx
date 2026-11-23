import { createRootRoute, createRoute, createRouter } from '@tanstack/react-router'

import { AppShell } from './components/AppShell'
import { DesignPage } from './pages/DesignPage'
import { HistoryPage } from './pages/HistoryPage'
import { NotFoundPage } from './pages/NotFoundPage'
import { OnboardingPage } from './pages/OnboardingPage'
import { QueuePage } from './pages/QueuePage'
import { parseSearchParams } from './pages/search/searchParams'
import { SearchRoute } from './pages/search/SearchRoute'
import { SettingsPage } from './pages/SettingsPage'

const rootRoute = createRootRoute({
  component: AppShell,
  notFoundComponent: NotFoundPage,
})

// Search is the landing page; the query and sort live in the URL so a
// search can be reloaded, shared and navigated back to.
const searchRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  component: SearchRoute,
  validateSearch: parseSearchParams,
})

// The component gallery exists only in development builds.
const devRoutes = import.meta.env.DEV
  ? [createRoute({ getParentRoute: () => rootRoute, path: '/design', component: DesignPage })]
  : []

const routeTree = rootRoute.addChildren([
  searchRoute,
  // /queue/<id> is the queue with that job's detail drawer open.
  createRoute({ getParentRoute: () => rootRoute, path: '/queue', component: QueuePage }),
  createRoute({ getParentRoute: () => rootRoute, path: '/queue/$jobId', component: QueuePage }),
  createRoute({ getParentRoute: () => rootRoute, path: '/history', component: HistoryPage }),
  createRoute({ getParentRoute: () => rootRoute, path: '/history/$jobId', component: HistoryPage }),
  createRoute({ getParentRoute: () => rootRoute, path: '/welcome', component: OnboardingPage }),
  createRoute({ getParentRoute: () => rootRoute, path: '/settings', component: SettingsPage }),
  createRoute({
    getParentRoute: () => rootRoute,
    path: '/settings/$section',
    component: SettingsPage,
  }),
  ...devRoutes,
])

export const router = createRouter({ routeTree })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
