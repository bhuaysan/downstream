import { State } from '../../components/ui/State'

/** Inside a settings form while the daemon is offline. */
export function OfflineNote() {
  return (
    <p className="flex flex-wrap items-center gap-x-2.5 text-small text-mute">
      <State state="idle" className="text-ink-2">
        Offline
      </State>
      Saving and testing wait until Downstream answers again.
    </p>
  )
}
