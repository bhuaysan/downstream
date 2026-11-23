import { cn } from '../../lib/cn'

// Placeholder in the shape of real content. Used for first loads only;
// refreshes keep showing the old data.
export function Skeleton({ className }: { className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        'block animate-shimmer rounded-sm bg-[linear-gradient(90deg,var(--c-raised)_0%,var(--c-line)_50%,var(--c-raised)_100%)] bg-[length:200%_100%]',
        className,
      )}
    />
  )
}
