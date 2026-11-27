import { Button } from '../../components/ui/Button'
import { Icon } from '../../components/ui/Icon'

interface Props {
  dirty: boolean
  saving: boolean
  justSaved: boolean
  disabled: boolean
  onDiscard: () => void
}

// Sticks to the bottom of the page while a page form has edits. Render it
// inside the <form>: Save submits it.
export function UnsavedBar({ dirty, saving, justSaved, disabled, onDiscard }: Props) {
  return (
    <div
      className="sticky bottom-[var(--runbar-clear,0px)] z-10 mt-auto bg-page py-3"
      role="status"
    >
      {(dirty || saving) && (
        <div className="flex items-center justify-between gap-3 rounded-surface border border-hair bg-page px-4 py-3">
          <span className="flex items-center gap-2 text-small">
            <span aria-hidden="true" className="size-2 rounded-full bg-wait" />
            Unsaved changes
          </span>
          <span className="flex items-center gap-2">
            <Button size="sm" disabled={saving} onClick={onDiscard}>
              Discard
            </Button>
            <Button
              size="sm"
              variant="primary"
              type="submit"
              loading={saving}
              disabled={disabled || saving}
            >
              Save
            </Button>
          </span>
        </div>
      )}
      {justSaved && !dirty && !saving && (
        <p className="flex items-center gap-1.5 px-1 py-2.5 text-small text-mute">
          <Icon name="check" size={14} className="text-done" />
          Saved
        </p>
      )}
    </div>
  )
}
