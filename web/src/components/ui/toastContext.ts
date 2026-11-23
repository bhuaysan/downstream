import { createContext, useContext } from 'react'

export interface ToastInput {
  tone: 'success' | 'error' | 'info'
  title: string
  detail?: string
  action?: { label: string; onClick: () => void }
}

export interface ToastApi {
  show: (toast: ToastInput) => void
}

export const ToastContext = createContext<ToastApi | null>(null)

export function useToast(): ToastApi {
  const api = useContext(ToastContext)
  if (!api) {
    throw new Error('useToast must be used inside <ToastProvider>')
  }
  return api
}
