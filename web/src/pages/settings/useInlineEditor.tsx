import { useState } from 'react'

import { ConfirmDialog } from './ConfirmDialog'
import { LeaveGuard } from './LeaveGuard'

/** What an editor is open for: a saved item's id, or "new". */
export type EditorTarget = string

/**
 * One inline editor per section. Opening another item, closing, or leaving
 * the page asks first while the open editor has unsaved edits. Closing puts
 * focus back on the button that opened the editor.
 */
export function useInlineEditor(section: string) {
  const [open, setOpen] = useState<EditorTarget | null>(null)
  const [dirty, setDirty] = useState(false)
  const [pending, setPending] = useState<{ next: EditorTarget | null } | null>(null)

  const toggleId = (target: EditorTarget) => `${section}-toggle-${target}`
  const editorId = (target: EditorTarget) => `${section}-editor-${target}`

  const apply = (next: EditorTarget | null) => {
    const previous = open
    setOpen(next)
    setDirty(false)
    if (next === null && previous !== null) {
      // After React has removed the editor and re-rendered the toggle.
      requestAnimationFrame(() => {
        document.getElementById(toggleId(previous))?.focus()
      })
    }
  }

  const request = (next: EditorTarget | null) => {
    if (next === open) {
      return
    }
    if (dirty) {
      setPending({ next })
    } else {
      apply(next)
    }
  }

  const dialogs = (
    <>
      <LeaveGuard dirty={dirty} />
      <ConfirmDialog
        open={pending !== null}
        title="Discard your changes?"
        confirmLabel="Discard"
        cancelLabel="Keep editing"
        danger
        onConfirm={() => {
          const next = pending?.next ?? null
          setPending(null)
          apply(next)
        }}
        onCancel={() => {
          setPending(null)
        }}
      >
        The changes in the open editor have not been saved.
      </ConfirmDialog>
    </>
  )

  return {
    open,
    /** Opens an editor, or closes with null; asks first when edits would be lost. */
    request,
    /** Opens the editor for `target`, or closes it when it is open. */
    toggle: (target: EditorTarget) => {
      request(open === target ? null : target)
    },
    /** Closes without asking, after a save or a delete. */
    done: () => {
      apply(null)
    },
    setDirty,
    toggleId,
    editorId,
    dialogs,
  }
}

export type InlineEditor = ReturnType<typeof useInlineEditor>
