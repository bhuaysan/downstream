import { useState, type KeyboardEvent } from 'react'

import { niceByteScale } from './niceScale'
import { toneBg, toneFill, type SeriesTone } from './seriesColors'
import { useWidth } from './useWidth'

export interface BarSeries {
  key: string
  label: string
  tone: SeriesTone
}

export interface BarDatum {
  key: string
  /** The tick under the bar when there is room, for example "12 Nov". */
  tick: string
  /** The full name of the bucket, for the tooltip and the table. */
  title: string
  /** Bytes by series key; a missing key is zero. */
  values: Record<string, number>
}

interface Props {
  data: BarDatum[]
  /** Bottom to top. */
  series: BarSeries[]
  formatValue: (bytes: number) => string
  /** What the chart shows, for screen readers: "Downloaded per day, by server". */
  label: string
  height?: number
}

const left = 64
const bottom = 24
const top = 8
const minTickGap = 64

const total = (d: BarDatum): number => Object.values(d.values).reduce((a, b) => a + b, 0)

// Stacked bars of byte values per time bucket. A hairline grid, tick labels in
// mute, a legend above and the numbers as a hidden table and as the tooltip.
// Arrow keys move the tooltip, so the chart is usable without a pointer.
export function BarChart({ data, series, formatValue, label, height = 220 }: Props) {
  const [ref, width] = useWidth<HTMLDivElement>()
  const [active, setActive] = useState<number | null>(null)
  const plotW = Math.max(0, width - left)
  const plotH = height - top - bottom
  const { top: ceiling, step } = niceByteScale(Math.max(...data.map(total), 0))
  const column = data.length === 0 ? 0 : plotW / data.length
  const barW = Math.max(2, column * 0.72)
  const every = Math.max(1, Math.ceil(minTickGap / Math.max(column, 1)))
  const y = (value: number): number => top + plotH - (value / ceiling) * plotH
  const grid = Array.from({ length: Math.round(ceiling / step) + 1 }, (_, i) => i * step)

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      e.preventDefault()
      const delta = e.key === 'ArrowRight' ? 1 : -1
      setActive((a) => Math.min(data.length - 1, Math.max(0, (a ?? (delta > 0 ? -1 : data.length)) + delta)))
    } else if (e.key === 'Escape') {
      setActive(null)
    }
  }

  const shown = active === null ? undefined : data[active]
  return (
    <figure>
      <figcaption className="mb-3 flex flex-wrap gap-x-4 gap-y-1 text-label text-ink-2">
        <span className="sr-only">{label}. Legend:</span>
        {series.map((s) => (
          <span key={s.key} className="inline-flex items-center gap-1.5">
            <span aria-hidden="true" className={`inline-block size-2.5 rounded-part ${toneBg[s.tone]}`} />
            {s.label}
          </span>
        ))}
      </figcaption>
      <div ref={ref} className="relative">
        {width > 0 && (
          <svg
            width={width}
            height={height}
            role="group"
            aria-label={`${label}. Use the left and right arrow keys to read each bar.`}
            tabIndex={0}
            onKeyDown={onKeyDown}
            onBlur={() => {
              setActive(null)
            }}
            onMouseLeave={() => {
              setActive(null)
            }}
            className="block rounded-part"
          >
            {grid.map((value) => (
              <g key={value}>
                <line
                  x1={left}
                  x2={width}
                  y1={y(value)}
                  y2={y(value)}
                  className="stroke-hair"
                  strokeWidth={1}
                />
                <text
                  x={left - 8}
                  y={y(value)}
                  textAnchor="end"
                  dominantBaseline="middle"
                  className="fill-mute text-label tabular-nums"
                >
                  {value === 0 ? '0' : formatValue(value)}
                </text>
              </g>
            ))}
            {data.map((d, i) => {
              const x = left + i * column
              let base = y(0)
              return (
                <g
                  key={d.key}
                  aria-hidden="true"
                  onMouseEnter={() => {
                    setActive(i)
                  }}
                >
                  <rect
                    x={x}
                    y={top}
                    width={column}
                    height={plotH}
                    className={i === active ? 'fill-rise' : 'fill-transparent'}
                  />
                  {series.map((s) => {
                    const value = d.values[s.key] ?? 0
                    if (value <= 0) {
                      return null
                    }
                    const h = Math.max(2, (value / ceiling) * plotH)
                    base -= h
                    return (
                      <rect
                        key={s.key}
                        x={x + (column - barW) / 2}
                        y={base}
                        width={barW}
                        height={h}
                        className={`${toneFill[s.tone]} stroke-page`}
                        strokeWidth={1}
                      />
                    )
                  })}
                  {i % every === 0 && (
                    <text
                      x={x + column / 2}
                      y={height - 6}
                      textAnchor="middle"
                      className="fill-mute text-label"
                    >
                      {d.tick}
                    </text>
                  )}
                </g>
              )
            })}
          </svg>
        )}
        {shown && active !== null && (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute top-2 z-10 min-w-40 rounded-control border border-hair bg-rise px-3 py-2 text-label text-ink-2"
            style={{
              left: Math.min(Math.max(0, left + (active + 0.5) * column + 12), Math.max(0, width - 176)),
            }}
          >
            <div className="font-medium text-ink">{shown.title}</div>
            <div className="tabular-nums">{formatValue(total(shown))} in total</div>
            {series
              .filter((s) => (shown.values[s.key] ?? 0) > 0)
              .map((s) => (
                <div key={s.key} className="flex items-center justify-between gap-3 tabular-nums">
                  <span className="inline-flex items-center gap-1.5">
                    <span className={`inline-block size-2 rounded-part ${toneBg[s.tone]}`} />
                    {s.label}
                  </span>
                  {formatValue(shown.values[s.key] ?? 0)}
                </div>
              ))}
          </div>
        )}
      </div>
      <table className="sr-only">
        <caption>{label}</caption>
        <thead>
          <tr>
            <th scope="col">Period</th>
            {series.map((s) => (
              <th key={s.key} scope="col">
                {s.label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {data.map((d) => (
            <tr key={d.key}>
              <th scope="row">{d.title}</th>
              {series.map((s) => (
                <td key={s.key}>{formatValue(d.values[s.key] ?? 0)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </figure>
  )
}
