import { useState } from 'react'

import { Button } from './ui/Button'
import { Dialog } from './ui/Dialog'
import { Switch } from './ui/Switch'

interface Props {
  /** The jobs to delete; the dialog is open while this is not empty. */
  jobs: { id: string; name: string }[]
  /** Deleting finished entries from History instead of jobs from the queue. */
  fromHistory?: boolean
  onClose: () => void
  onConfirm: (deleteFiles: boolean) => void
}

export function DeleteJobsDialog({ jobs, fromHistory = false, onClose, onConfirm }: Props) {
  const [deleteFiles, setDeleteFiles] = useState(false)
  const count = jobs.length
  const close = () => {
    setDeleteFiles(false)
    onClose()
  }
  return (
    <Dialog
      open={count > 0}
      onClose={close}
      title={
        fromHistory
          ? 'Delete this history entry?'
          : count === 1
            ? 'Delete this job?'
            : `Delete ${String(count)} jobs?`
      }
      footer={
        <>
          <Button onClick={close}>Cancel</Button>
          <Button
            variant="danger"
            icon="trash"
            onClick={() => {
              onConfirm(deleteFiles)
              setDeleteFiles(false)
            }}
          >
            Delete
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <ul className="flex flex-col gap-1 font-mono text-xs break-all">
          {jobs.slice(0, 4).map((j) => (
            <li key={j.id}>{j.name}</li>
          ))}
          {count > 4 && <li className="font-sans text-muted">and {count - 4} more</li>}
        </ul>
        <p className="text-sm text-muted">
          {fromHistory
            ? 'The entry is removed from History.'
            : 'The job leaves the queue and is not added to History.'}
        </p>
        <Switch
          checked={deleteFiles}
          onChange={setDeleteFiles}
          label={fromHistory ? 'Also delete the files' : 'Also delete downloaded files'}
          description={
            fromHistory
              ? 'Removes the finished files from disk. Off keeps them.'
              : 'Removes what was already downloaded. Off keeps the files on disk.'
          }
        />
      </div>
    </Dialog>
  )
}
