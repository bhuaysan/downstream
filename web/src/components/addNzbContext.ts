import { createContext, useContext } from 'react'

export interface AddNzbInitial {
  files?: File[]
  url?: string
}

export interface AddNzbOpener {
  open: (initial?: AddNzbInitial) => void
}

export const AddNzbContext = createContext<AddNzbOpener | null>(null)

/** Opens the Add NZB dialog, optionally pre-filled with dropped files or a pasted link. */
export function useAddNzbDialog(): AddNzbOpener {
  const opener = useContext(AddNzbContext)
  if (!opener) {
    throw new Error('useAddNzbDialog must be used inside <AddNzbHost>')
  }
  return opener
}
