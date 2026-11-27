import { createContext, useContext } from 'react'

import type { AddNzbInitial } from '../addNzbContext'

/** "queue" lists the jobs; "add" puts the Add NZB form above them. */
export type SheetMode = 'queue' | 'add'

export interface SheetState {
  open: boolean
  mode: SheetMode
  /** Bumped on every open into "add", so the form starts fresh. */
  session: number
  initial: AddNzbInitial
}

export interface SheetApi {
  state: SheetState
  openQueue: () => void
  openAdd: (initial?: AddNzbInitial) => void
  /** Closes the sheet and returns focus to where it was opened from. */
  close: () => void
  /** Closes the sheet for a link in it; focus goes to the new page. */
  leave: () => void
  /** Switches an open sheet from "add" back to the job list. */
  showQueue: () => void
}

export const SheetContext = createContext<SheetApi | null>(null)

/** The queue sheet that pulls up from the run bar. */
export function useSheet(): SheetApi {
  const api = useContext(SheetContext)
  if (!api) {
    throw new Error('useSheet must be used inside <SheetHost>')
  }
  return api
}
