import type { HTMLAttributes, ReactNode, TdHTMLAttributes, ThHTMLAttributes } from 'react'

import { cn } from '../../lib/cn'
import { Icon } from './Icon'

// Dense data table primitives. Rows are 36 px; release names and numbers
// use the mono face via the `mono` cell prop.

export function Table({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div className={cn('overflow-x-auto rounded-lg border border-line', className)}>
      <table className="w-full border-collapse text-sm">{children}</table>
    </div>
  )
}

export function THead({ children }: { children: ReactNode }) {
  return <thead className="bg-surface text-left">{children}</thead>
}

interface ThProps extends ThHTMLAttributes<HTMLTableCellElement> {
  sort?: 'ascending' | 'descending' | 'none'
  onSort?: () => void
}

export function Th({ sort, onSort, children, className, ...rest }: ThProps) {
  const content = onSort ? (
    <button type="button" onClick={onSort} className="inline-flex items-center gap-1 hover:text-fg">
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
      className={cn(
        'h-8 border-b border-line px-3 text-xs font-medium whitespace-nowrap text-muted',
        className,
      )}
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
      aria-selected={selected || undefined}
      className={cn(
        'border-b border-line last:border-b-0 hover:bg-raised/50',
        selected && 'bg-raised hover:bg-raised',
        flash && 'animate-flash',
        className,
      )}
      {...rest}
    />
  )
}

interface TdProps extends TdHTMLAttributes<HTMLTableCellElement> {
  mono?: boolean
  muted?: boolean
  /** Let the content wrap (the caller sets its own white-space rules). */
  wrap?: boolean
}

export function Td({ mono = false, muted = false, wrap = false, className, ...rest }: TdProps) {
  return (
    <td
      className={cn(
        'h-9 px-3',
        !wrap && 'whitespace-nowrap',
        mono && 'font-mono text-xs',
        muted && 'text-muted',
        className,
      )}
      {...rest}
    />
  )
}
