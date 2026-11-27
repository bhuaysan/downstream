import type { HTMLAttributes, ReactNode, TdHTMLAttributes, ThHTMLAttributes } from 'react'

import { cn } from '../../lib/cn'
import { Icon } from './Icon'

// Table primitives. No frame: rows are divided by a hairline in the raised
// tone and take the raised fill on hover or selection. Rows are 56 px.
// A selected row also gets a bar on its leading edge, so the selection
// reads without the fill. A hovered or selected row steps the button fill
// (--btn) one tone up, like surface-rise, and gives badges an edge
// (--tag-edge), so both stay visible on the raised fill.

export function Table({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div className={cn('overflow-x-auto', className)}>
      <table className="w-full border-collapse text-body">{children}</table>
    </div>
  )
}

export function THead({ children }: { children: ReactNode }) {
  return <thead className="text-left">{children}</thead>
}

interface ThProps extends ThHTMLAttributes<HTMLTableCellElement> {
  sort?: 'ascending' | 'descending' | 'none'
  onSort?: () => void
}

export function Th({ sort, onSort, children, className, ...rest }: ThProps) {
  const content = onSort ? (
    <button
      type="button"
      onClick={onSort}
      className="inline-flex items-center gap-1 rounded-part hover:text-ink"
    >
      {children}
      {sort && sort !== 'none' && (
        <Icon name={sort === 'ascending' ? 'arrowUp' : 'arrowDown'} size={12} />
      )}
    </button>
  ) : (
    children
  )
  return (
    <th
      scope="col"
      aria-sort={sort}
      className={cn('h-7 px-3 text-label font-medium whitespace-nowrap text-mute', className)}
      {...rest}
    >
      {content}
    </th>
  )
}

interface TrProps extends HTMLAttributes<HTMLTableRowElement> {
  selected?: boolean
  flash?: boolean
}

export function Tr({ selected = false, flash = false, className, ...rest }: TrProps) {
  return (
    <tr
      className={cn(
        'border-t border-rise transition-colors hover:bg-rise',
        'hover:[--btn-edge:color-mix(in_srgb,var(--hair)_60%,var(--mute))] hover:[--btn-hover:color-mix(in_srgb,var(--hair)_70%,var(--ink))] hover:[--btn:var(--hair)] hover:[--tag-edge:var(--edge)]',
        selected &&
          'bg-rise [--btn-edge:color-mix(in_srgb,var(--hair)_60%,var(--mute))] [--btn-hover:color-mix(in_srgb,var(--hair)_70%,var(--ink))] [--btn:var(--hair)] [--tag-edge:var(--edge)] [&>td:first-child]:shadow-[inset_3px_0_0_var(--ink-2)]',
        flash && 'animate-flash',
        className,
      )}
      {...rest}
    />
  )
}

interface TdProps extends TdHTMLAttributes<HTMLTableCellElement> {
  muted?: boolean
  /** Let the content wrap (the caller sets its own white-space rules). */
  wrap?: boolean
}

export function Td({ muted = false, wrap = false, className, ...rest }: TdProps) {
  return (
    <td
      className={cn(
        'h-14 px-3 align-middle',
        !wrap && 'whitespace-nowrap',
        muted && 'text-mute',
        className,
      )}
      {...rest}
    />
  )
}
