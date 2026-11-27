import { cn } from '../../lib/cn'

interface Props {
  count: number
  /** Read after the section name, for example "2 running". */
  label: string
  /** Frost means running now; the plain count is for anything else. */
  running: boolean
  className?: string
}

/** The small count next to a section name: running jobs, new failures. */
export function NavCount({ count, label, running, className }: Props) {
  return (
    <span
      className={cn(
        'h-[18px] min-w-[18px] rounded-full px-[5px] text-center text-label leading-[18px] font-semibold',
        running ? 'bg-frost text-on-frost' : 'bg-hair text-ink',
        className,
      )}
    >
      <span aria-hidden="true">{count}</span>
      <span className="sr-only">, {label}</span>
    </span>
  )
}
