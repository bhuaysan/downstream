import { cn } from '../lib/cn'
import { linePath, speedScaleMax } from '../lib/sparkPath'

const W = 48
const H = 14

// The last minute of download speed as a tiny line next to the speed in the
// status line. Decorative: the number beside it already says the value.
export function SpeedSparkline({
  samples,
  limit,
  className,
}: {
  samples: readonly number[]
  limit: number | null
  className?: string
}) {
  const max = speedScaleMax(samples, limit)
  return (
    <svg
      aria-hidden="true"
      width={W}
      height={H}
      viewBox={`0 -1 ${String(W)} ${String(H + 2)}`}
      className={cn('shrink-0 overflow-visible text-accent', className)}
    >
      <line x1={0} x2={W} y1={H} y2={H} className="stroke-line" strokeWidth={1} />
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
