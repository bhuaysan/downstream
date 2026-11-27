import { cn } from '../lib/cn'
import { linePath, SPEED_WINDOW, speedScaleMax } from '../lib/sparkPath'

const W = 48
const H = 14

// The last minute of download speed as a tiny line next to the speed in the
// status line. Decorative: the number beside it already says the value.
// Fewer than 60 samples (the first minute) start further right; an empty or
// all-zero history draws nothing or a flat line on the baseline.
export function SpeedSparkline(props: {
  samples: readonly number[]
  limit: number | null
  className?: string
}) {
  const { limit, className } = props
  const samples = props.samples.slice(-SPEED_WINDOW)
  const max = speedScaleMax(samples, limit)
  return (
    <svg
      aria-hidden="true"
      width={W}
      height={H}
      viewBox={`0 -1 ${String(W)} ${String(H + 2)}`}
      className={cn('shrink-0 overflow-visible text-frost', className)}
    >
      <line x1={0} x2={W} y1={H} y2={H} className="stroke-hair" strokeWidth={1} />
      <path
        d={linePath(samples, max, W, H)}
        fill="none"
        stroke="currentColor"
        strokeWidth={1.5}
        strokeLinejoin="round"
        strokeLinecap="round"
      />
    </svg>
  )
}
