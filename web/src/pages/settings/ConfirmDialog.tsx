import type { ReactNode } from 'react'

import { Button } from '../../components/ui/Button'
import { Dialog } from '../../components/ui/Dialog'

interface Props {
  open: boolean
  title: string
  children: ReactNode
  confirmLabel: string
  cancelLabel?: string
  danger?: boolean
  onConfirm: () => void
  onCancel: () => void
}

export function ConfirmDialog(props: Props) {
  return (
    <Dialog
      open={props.open}
      onClose={props.onCancel}
      title={props.title}
      footer={
        <>
          <Button onClick={props.onCancel}>{props.cancelLabel ?? 'Cancel'}</Button>
          <Button
            variant={props.danger ? 'danger' : 'primary'}
            icon={props.danger ? 'trash' : undefined}
            onClick={props.onConfirm}
          >
            {props.confirmLabel}
          </Button>
        </>
      }
    >
      <div className="text-small text-mute">{props.children}</div>
    </Dialog>
  )
}
