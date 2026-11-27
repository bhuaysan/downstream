import { useState, type ReactNode } from 'react'

import { Dialog } from '../../components/ui/Dialog'
import { ConfirmDialog } from './ConfirmDialog'

interface Props {
  title: string
  /** True while the form has edits that closing would lose. */
  dirty: boolean
  offline: boolean
  onClose: () => void
  children: ReactNode
  /** Receives `close`, which asks before discarding edits. */
  footer: (close: () => void) => ReactNode
}

// A right-hand drawer that asks before throwing edits away. Esc, the backdrop
// and the close button all go through the same check. The native dialog
// closes itself on Esc, so the drawer is re-opened when the user keeps editing.
export function DrawerShell({ title, dirty, offline, onClose, children, footer }: Props) {
  const [open, setOpen] = useState(true)
  const [confirming, setConfirming] = useState(false)

  const leave = () => {
    setConfirming(false)
    onClose()
  }
  const request = () => {
    if (!dirty) {
      leave()
      return
    }
    setOpen(false)
    setConfirming(true)
  }
  const keepEditing = () => {
    setConfirming(false)
    setOpen(true)
  }

  return (
    <>
      <Dialog
        open={open}
        onClose={request}
        title={title}
        variant="drawer"
        footer={
          <>
            {offline && (
              <p className="mr-auto self-center text-label text-mute">
                Saving and testing are paused while Downstream is offline.
              </p>
            )}
            {footer(request)}
          </>
        }
      >
        {children}
      </Dialog>
      <ConfirmDialog
        open={confirming}
        title="Discard your changes?"
        confirmLabel="Discard"
        cancelLabel="Keep editing"
        danger
        onConfirm={leave}
        onCancel={keepEditing}
      >
        The changes in this form have not been saved.
      </ConfirmDialog>
    </>
  )
}
