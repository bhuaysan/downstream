import { Icon } from './ui/Icon'

export function OfflineBanner() {
  return (
    <div
      role="alert"
      className="flex items-center gap-2 border-b border-danger/40 bg-danger/10 px-6 py-2 text-sm text-fg"
    >
      <Icon name="alert" className="text-danger" />
      Can't reach Downstream. Retrying… What you see may be out of date, and actions are paused
      until it is back.
    </div>
  )
}
