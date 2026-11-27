import { useBlocker } from '@tanstack/react-router'

import { ConfirmDialog } from './ConfirmDialog'

// Asks before a navigation (another settings section, another page, a
// shortcut such as g q, or closing the tab) throws unsaved edits away.
export function LeaveGuard({ dirty }: { dirty: boolean }) {
  const blocker = useBlocker({
    shouldBlockFn: () => dirty,
    enableBeforeUnload: () => dirty,
    withResolver: true,
  })
  const blocked = blocker.status === 'blocked'
  return (
    <ConfirmDialog
      open={blocked}
      title="Discard your changes?"
      confirmLabel="Discard"
      cancelLabel="Keep editing"
      danger
      onConfirm={() => {
        if (blocker.status === 'blocked') {
          blocker.proceed()
        }
      }}
      onCancel={() => {
        if (blocker.status === 'blocked') {
          blocker.reset()
        }
      }}
    >
      The changes in this form have not been saved.
    </ConfirmDialog>
  )
}
