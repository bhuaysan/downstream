import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'

import { useHotkeys } from '../lib/useHotkeys'
import { AddNzbContext, type AddNzbInitial } from './addNzbContext'
import { AddNzbDialog } from './AddNzbDialog'
import { DropOverlay } from './DropOverlay'

const linkPattern = /^https?:\/\/\S+$/i

function isTypingTarget(target: EventTarget | null): boolean {
  return (
    target instanceof HTMLElement &&
    (target.isContentEditable ||
      target instanceof HTMLInputElement ||
      target instanceof HTMLTextAreaElement ||
      target instanceof HTMLSelectElement)
  )
}

interface DialogState {
  open: boolean
  /** Bumped on every open so the form starts fresh. */
  session: number
  initial: AddNzbInitial
}

/** Owns the Add NZB dialog: the `a` key, dropped files and pasted links all open it. */
export function AddNzbHost({ children }: { children: ReactNode }) {
  const [state, setState] = useState<DialogState>({ open: false, session: 0, initial: {} })

  const open = useCallback((initial?: AddNzbInitial) => {
    setState((s) =>
      s.open && initial === undefined
        ? s
        : { open: true, session: s.session + 1, initial: initial ?? {} },
    )
  }, [])
  const dropFiles = useCallback(
    (files: File[]) => {
      open({ files })
    },
    [open],
  )
  const value = useMemo(() => ({ open }), [open])

  useHotkeys({
    a: () => {
      open()
    },
  })

  useEffect(() => {
    const onPaste = (e: ClipboardEvent) => {
      if (isTypingTarget(e.target) || document.querySelector('dialog[open]')) {
        return
      }
      const text = e.clipboardData?.getData('text').trim() ?? ''
      if (linkPattern.test(text)) {
        e.preventDefault()
        open({ url: text })
      }
    }
    document.addEventListener('paste', onPaste)
    return () => {
      document.removeEventListener('paste', onPaste)
    }
  }, [open])

  return (
    <AddNzbContext.Provider value={value}>
      {children}
      <DropOverlay onDropFiles={dropFiles} />
      <AddNzbDialog
        key={state.session}
        open={state.open}
        initial={state.initial}
        onClose={() => {
          setState((s) => ({ ...s, open: false }))
        }}
      />
    </AddNzbContext.Provider>
  )
}
