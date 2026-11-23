import { useState, type KeyboardEvent, type PointerEvent } from 'react'

import { cn } from '../../lib/cn'
import { formatSpeed } from '../../lib/format'
import {
  areaPath,
  linePath,
  sampleX,
  SPEED_WINDOW,
  speedScaleMax,
  speedSummary,
  valueY,
} from '../../lib/sparkPath'

// Drawing box; the SVG stretches to the panel width, strokes keep 1–2 px.
const W = 600
const H = 100

/** "40.0 MB/s" → "40 MB/s", "2.50 MB/s" → "2.5 MB/s" for axis ticks. */
function tickLabel(bytesPerSecond: number): string {
  return formatSpeed(bytesPerSecond)
    .replace(/(\.\d*?)0+(?= )/, '$1')
    .replace(/\.(?= )/, '')
}

function agoLabel(secondsAgo: number): string {
  return secondsAgo === 0 ? 'now' : `${String(secondsAgo)} s ago`
}

// Download speed over the last minute, above the queue table. One series,
// so no legend: the title names it. Hover or arrow keys read single seconds.
export function SpeedPanel(props: {
  samples: readonly number[]
  speed: number
  limit: number | null
  paused: boolean
}) {
  const { samples, limit, paused } = props
  const n = samples.length
  const max = speedScaleMax(samples, limit)
  const { average, peak } = speedSummary(samples)
  const now = paused ? 0 : props.speed
  const idle = peak === 0

  // Hovered point as "seconds ago", so it stays put while new samples arrive.
  const [secondsAgo, setSecondsAgo] = useState<number | null>(null)
  const index = secondsAgo === null ? null : n - 1 - secondsAgo
  const hovered = index !== null && index >= 0 ? samples[index] : undefined

  const onPointer = (e: PointerEvent<HTMLDivElement>) => {
    if (n === 0) {
      return
    }
    const rect = e.currentTarget.getBoundingClientRect()
    const slot = Math.round(((e.clientX - rect.left) / rect.width) * (SPEED_WINDOW - 1))
    const i = Math.min(n - 1, Math.max(0, slot - (SPEED_WINDOW - n)))
    setSecondsAgo(n - 1 - i)
  }

  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (n === 0) {
      return
    }
    const current = secondsAgo ?? 0
    const step = { ArrowLeft: 1, ArrowRight: -1, Home: n - 1 - current, End: -current }[e.key]
    if (step === undefined) {
      return
    }
    e.preventDefault()
    setSecondsAgo(Math.min(n - 1, Math.max(0, current + step)))
  }

  const summary = idle
    ? 'Download speed over the last minute: nothing downloaded.'
    : `Download speed over the last minute: now ${formatSpeed(now)}, average ${formatSpeed(average)}, peak ${formatSpeed(peak)}.`
  const pct = (i: number) => (sampleX(i, n, W) / W) * 100
  const lastY = n > 0 ? (valueY(samples[n - 1] ?? 0, max, H) / H) * 100 : 100

  return (
    <section
      aria-labelledby="speed-title"
      className="flex flex-col gap-3 rounded-lg border border-line bg-surface px-4 pt-3 pb-2"
    >
      <header className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1">
        <h2 id="speed-title" className="flex items-baseline gap-2 text-sm font-medium">
          Speed
          <span className="text-xs font-normal text-muted">last minute</span>
          {paused && <span className="font-mono text-xs font-normal text-warn">paused</span>}
        </h2>
        <dl className="flex flex-wrap gap-x-5 gap-y-1 font-mono text-xs">
          <Stat label="now" value={formatSpeed(now)} strong />
          <Stat label="avg" value={formatSpeed(average)} />
          <Stat label="peak" value={formatSpeed(peak)} />
          {limit !== null && <Stat label="limit" value={tickLabel(limit)} />}
        </dl>
      </header>

      <div className="flex gap-2">
        <div
          aria-hidden="true"
          className={cn(
            'relative hidden w-16 shrink-0 font-mono text-2xs whitespace-nowrap text-subtle sm:block',
            idle && 'invisible',
          )}
        >
          {[max, max / 2, 0].map((v) => (
            <span
              key={v}
              className="absolute right-0 -translate-y-1/2"
              style={{ top: `${String((valueY(v, max, H) / H) * 100)}%` }}
            >
              {tickLabel(v)}
            </span>
          ))}
        </div>

        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div
            role="img"
            aria-label={summary}
            tabIndex={0}
            onPointerMove={onPointer}
            onPointerLeave={() => {
              setSecondsAgo(null)
            }}
            onKeyDown={onKey}
            onBlur={() => {
              setSecondsAgo(null)
            }}
            className="relative h-14 rounded-sm sm:h-24"
          >
            <svg
              viewBox={`0 0 ${String(W)} ${String(H)}`}
              preserveAspectRatio="none"
              className="absolute inset-0 size-full overflow-visible text-accent"
            >
              {[max, max / 2].map((v) => (
                <line
                  key={v}
                  x1={0}
                  x2={W}
                  y1={valueY(v, max, H)}
                  y2={valueY(v, max, H)}
                  className="stroke-line"
                  strokeWidth={1}
                  vectorEffect="non-scaling-stroke"
                />
              ))}
              <line
                x1={0}
                x2={W}
                y1={H}
                y2={H}
                className="stroke-line-strong"
                strokeWidth={1}
                vectorEffect="non-scaling-stroke"
              />
              {limit !== null && (
                <line
                  x1={0}
                  x2={W}
                  y1={valueY(limit, max, H)}
                  y2={valueY(limit, max, H)}
                  className="stroke-warn"
                  strokeWidth={1}
                  vectorEffect="non-scaling-stroke"
                />
              )}
              <path d={areaPath(samples, max, W, H)} fill="currentColor" fillOpacity={0.1} />
              <path
                d={linePath(samples, max, W, H)}
                fill="none"
                stroke="currentColor"
                strokeWidth={2}
                strokeLinejoin="round"
                strokeLinecap="round"
                vectorEffect="non-scaling-stroke"
              />
              {index !== null && index >= 0 && (
                <line
                  x1={sampleX(index, n, W)}
                  x2={sampleX(index, n, W)}
                  y1={0}
                  y2={H}
                  className="stroke-muted"
                  strokeWidth={1}
                  vectorEffect="non-scaling-stroke"
                />
              )}
            </svg>

            {n > 0 && (
              <span
                aria-hidden="true"
                className="absolute size-2 -translate-1/2 rounded-full bg-accent ring-2 ring-surface"
                style={{ left: '100%', top: `${String(lastY)}%` }}
              />
            )}

            {limit !== null && (
              <span
                aria-hidden="true"
                className="absolute left-1 -translate-y-full pb-0.5 font-mono text-2xs text-muted"
                style={{ top: `${String((valueY(limit, max, H) / H) * 100)}%` }}
              >
                limit
              </span>
            )}

            {idle && (
              <p className="absolute inset-0 flex items-center justify-center text-xs text-muted">
                Nothing downloaded in the last minute.
              </p>
            )}

            {index !== null && index >= 0 && hovered !== undefined && (
              <div
                aria-hidden="true"
                className={cn(
                  'pointer-events-none absolute -top-1 z-10 flex -translate-y-full flex-col rounded-md border border-line bg-raised px-2 py-1 whitespace-nowrap shadow-sm',
                  pct(index) > 75 ? '-translate-x-full' : pct(index) > 25 && '-translate-x-1/2',
                )}
                style={{ left: `${String(pct(index))}%` }}
              >
                <span className="font-mono text-xs font-medium text-fg">
                  {formatSpeed(hovered)}
                </span>
                <span className="text-2xs text-muted">{agoLabel(secondsAgo ?? 0)}</span>
              </div>
            )}
          </div>

          <div aria-hidden="true" className="flex justify-between font-mono text-2xs text-subtle">
            <span>60 s ago</span>
            <span>now</span>
          </div>

          <p aria-live="polite" className="sr-only">
            {hovered !== undefined ? `${formatSpeed(hovered)}, ${agoLabel(secondsAgo ?? 0)}` : ''}
          </p>
        </div>
      </div>
    </section>
  )
}

function Stat(props: { label: string; value: string; strong?: boolean }) {
  return (
    <div className="flex items-baseline gap-1.5">
      <dt className="text-subtle">{props.label}</dt>
      <dd className={cn('whitespace-nowrap', props.strong ? 'text-fg' : 'text-muted')}>
        {props.value}
      </dd>
    </div>
  )
}
