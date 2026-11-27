import type { ReactNode } from 'react'

import { Button } from '../../components/ui/Button'
import { State } from '../../components/ui/State'

interface Props {
  dirty: boolean
  saving: boolean
  /** Shows "Saved" for a moment after a page form was saved. */
  justSaved?: boolean
  /** Saving is not possible, for example while Downstream is offline. */
  disabled: boolean
  /** A form with nothing to save yet can still be saved (a new item). */
  saveWhenClean?: boolean
  saveLabel: string
  onDiscard: () => void
  /** Before the state word, for example "Delete server". */
  start?: ReactNode
}

// The end of a settings form: what is unsaved, Discard and Save. It sits in
// the flow of the form instead of sticking to the window bottom, so neither
// the run bar nor a toast ever covers it. Render it inside the <form>: Save
// submits it.
export function SaveBar(props: Props) {
  const { dirty, saving } = props
  return (
    <div className="mt-3 flex flex-wrap items-center gap-3 text-small text-ink-2">
      {props.start}
      <span role="status" className="min-h-5">
        {dirty ? (
          <State state="waiting">Unsaved changes</State>
        ) : props.justSaved && !saving ? (
          <State state="ok">Saved</State>
        ) : null}
      </span>
      <span className="ml-auto flex flex-wrap gap-3">
        {dirty && (
          <Button variant="outline" disabled={saving} onClick={props.onDiscard}>
            Discard
          </Button>
        )}
        <Button
          variant="primary"
          type="submit"
          loading={saving}
          disabled={props.disabled || saving || (!dirty && props.saveWhenClean !== true)}
        >
          {props.saveLabel}
        </Button>
      </span>
    </div>
  )
}
