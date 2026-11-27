import { cn } from '../../lib/cn'

export type Variant = 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger'
export type Size = 'sm' | 'md'

// primary: frost, the one main action of a view (Grab, Save, Add).
// secondary: a tonal fill one step above its surface.
// outline: a hairline, for the second action next to a secondary one.
// ghost: no fill until hovered, for icon buttons and quiet actions.
// danger: an outline with the failed colour, for deleting; hover strengthens the edge
// instead of filling, so the word keeps its contrast on raised surfaces.
const variants: Record<Variant, string> = {
  primary:
    'border-transparent bg-frost font-semibold text-on-frost hover:bg-[color-mix(in_srgb,var(--frost)_86%,var(--ink))]',
  secondary: 'border-transparent bg-(--btn) text-ink hover:bg-(--btn-hover)',
  outline: 'border-(--btn-edge) bg-transparent text-ink hover:bg-(--btn)',
  ghost: 'border-transparent bg-transparent text-mute hover:bg-(--btn) hover:text-ink',
  danger: 'border-(--btn-edge) bg-transparent text-fail hover:border-fail',
}

const sizes: Record<Size, string> = {
  sm: 'h-7.5 gap-1.5 px-3 pointer-coarse:h-11',
  md: 'h-9 gap-2 px-3.5 pointer-coarse:h-11',
}

/** The classes of a button, for a link that looks like one (Link to a page). */
export function buttonClasses(
  variant: Variant = 'secondary',
  size: Size = 'md',
  className?: string,
) {
  return cn(
    'inline-flex shrink-0 items-center justify-center rounded-control border text-small font-medium whitespace-nowrap transition-[background-color,color,opacity] select-none disabled:cursor-not-allowed disabled:opacity-50 aria-busy:opacity-70',
    variants[variant],
    sizes[size],
    className,
  )
}
