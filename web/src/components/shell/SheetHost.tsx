import { useRouterState } from '@tanstack/react-router'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'

import { useConnection } from '../../api/useConnection'
import { useHotkeys } from '../../lib/useHotkeys'
import { AddNzbContext, type AddNzbInitial } from '../addNzbContext'
import { DropOverlay } from '../DropOverlay'
import { SheetContext, type SheetApi, type SheetState } from './sheetContext'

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

interface HostState extends SheetState {
  /** The page the sheet was opened on; a link in it to another page closes it. */
  at: string
  /** Closed by leaving the page: focus goes to the new page, not the opener. */
  toMain: boolean
}

const closed: HostState = {
  open: false,
  mode: 'queue',
  session: 0,
  initial: {},
  at: '',
  toMain: false,
}

/**
 * Owns the queue sheet: "Open queue" in the run bar and "Add NZB" in the
 * top bar open it, and so do the `a` key, dropped files and pasted links
 * (in its Add NZB mode). Escape and a route change close it; focus goes
 * back to where it was opened from. It never opens while Downstream is
 * offline, and closes when the connection is lost.
 */
export function SheetHost({ children }: { children: ReactNode }) {
  const [state, setState] = useState<HostState>(closed)
  const returnTo = useRef<HTMLElement | null>(null)
  const offline = useConnection() === 'offline'
  const pathname = useRouterState({ select: (s) => s.location.pathname })

  // Losing the connection or leaving the page (a job link, "Job details")
  // closes the sheet. Adjusted during render, so it never shows a frame open.
  if (state.open && (offline || state.at !== pathname)) {
    setState((s) => ({ ...s, open: false, toMain: s.at !== pathname }))
  }

  // Only the first open records where focus came from; switching modes keeps it.
  const remember = () => {
    if (returnTo.current) {
      return
    }
    if (document.activeElement instanceof HTMLElement && document.activeElement !== document.body) {
      returnTo.current = document.activeElement
    }
  }

  const openQueue = useCallback(() => {
    if (offline) {
      return
    }
    remember()
    setState((s) => ({ ...s, open: true, mode: 'queue', at: pathname, toMain: false }))
  }, [offline, pathname])

  const openAdd = useCallback(
    (initial?: AddNzbInitial) => {
      if (offline) {
        return
      }
      remember()
      setState((s) =>
        s.open && s.mode === 'add' && initial === undefined
          ? s
          : {
              open: true,
              mode: 'add',
              session: s.session + 1,
              initial: initial ?? {},
              at: pathname,
              toMain: false,
            },
      )
    },
    [offline, pathname],
  )

  const close = useCallback(() => {
    setState((s) => (s.open ? { ...s, open: false } : s))
  }, [])

  // A link in the sheet: the new page takes focus, not the opener.
  const leave = useCallback(() => {
    setState((s) => (s.open ? { ...s, open: false, toMain: true } : s))
  }, [])

  const showQueue = useCallback(() => {
    setState((s) => ({ ...s, mode: 'queue' }))
  }, [])

  // Focus goes back to the opener once the page is no longer inert. When
  // the opener is gone (a link in the sheet changed the page), the page's
  // main region takes it.
  const wasOpen = useRef(false)
  useEffect(() => {
    if (state.open) {
      wasOpen.current = true
      return
    }
    if (!wasOpen.current) {
      return
    }
    wasOpen.current = false
    const target = returnTo.current
    returnTo.current = null
    if (!state.toMain && target?.isConnected && !target.closest('[inert]')) {
      target.focus({ preventScroll: true })
    } else {
      document.getElementById('main')?.focus({ preventScroll: true })
    }
  }, [state.open, state.toMain])

  useEffect(() => {
    if (!state.open) {
      return
    }
    const onKey = (e: KeyboardEvent) => {
      // A dialog on top of the sheet (shortcuts, delete) handles its own Escape.
      if (e.key === 'Escape' && !e.defaultPrevented && !document.querySelector('dialog[open]')) {
        e.preventDefault()
        close()
      }
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
    }
  }, [state.open, close])

  const dropFiles = useCallback(
    (files: File[]) => {
      openAdd({ files })
    },
    [openAdd],
  )

  useHotkeys({
    a: () => {
      openAdd()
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
        openAdd({ url: text })
      }
    }
    document.addEventListener('paste', onPaste)
    return () => {
      document.removeEventListener('paste', onPaste)
    }
  }, [openAdd])

  const api = useMemo<SheetApi>(
    () => ({ state, openQueue, openAdd, close, leave, showQueue }),
    [state, openQueue, openAdd, close, leave, showQueue],
  )
  const opener = useMemo(() => ({ open: openAdd }), [openAdd])

  return (
    <SheetContext.Provider value={api}>
      <AddNzbContext.Provider value={opener}>
        {children}
        <DropOverlay onDropFiles={dropFiles} />
      </AddNzbContext.Provider>
    </SheetContext.Provider>
  )
}
