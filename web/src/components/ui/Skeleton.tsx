import { cn } from '../../lib/cn'

// Placeholder in the shape of real content. Used for first loads only;
// refreshes keep showing the old data. A flat tone that breathes, no sweep.
export function Skeleton({ className }: { className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn('block animate-breathe rounded-part bg-rise', className)}
    />
  )
}
