import { Button } from '../../components/ui/Button'

/** The row above the editor of an item that does not exist yet. */
export function NewItemHead({ label, onClose }: { label: string; onClose: () => void }) {
  return (
    <div className="flex min-h-14 items-center justify-between gap-4 border-t border-rise">
      <span className="font-medium text-ink">{label}</span>
      <Button size="sm" onClick={onClose}>
        Close
      </Button>
    </div>
  )
}
