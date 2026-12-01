import { cn } from '../../lib/cn'
import { toneBg, type SeriesTone } from './seriesColors'

export interface HBarItem {
  key: string
  label: string
  value: number
  /** Text after the value, for example "12 jobs". */
  detail?: string
}

interface Props {
  items: HBarItem[]
  formatValue: (value: number) => string
  tone?: SeriesTone
  /** Names the list for screen readers. */
  label: string
}

// Ranked horizontal bars: the label over a track, the value as text beside
// it. The bar is the same length as its number, never the only carrier of it.
export function HBarList({ items, formatValue, tone = 'mid', label }: Props) {
  const max = Math.max(...items.map((i) => i.value), 0)
  return (
    <ul aria-label={label} className="flex flex-col gap-3">
      {items.map((item) => (
        <li key={item.key}>
          <div className="flex items-baseline justify-between gap-4 text-small">
            <span className="min-w-0 truncate text-ink">{item.label}</span>
            <span className="shrink-0 text-ink-2 tabular-nums">
              {formatValue(item.value)}
              {item.detail && <span className="ml-2 text-mute">{item.detail}</span>}
            </span>
          </div>
          <div aria-hidden="true" className="mt-1 h-1.5 rounded-part bg-hair">
            <div
              className={cn('h-full rounded-part', toneBg[tone])}
              style={{ width: `${String(max === 0 ? 0 : Math.max(2, (item.value / max) * 100))}%` }}
            />
          </div>
        </li>
      ))}
    </ul>
  )
}
