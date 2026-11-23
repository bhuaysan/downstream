/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** "1" serves the in-memory mock API instead of the daemon. */
  readonly VITE_API_MOCK?: string
}
