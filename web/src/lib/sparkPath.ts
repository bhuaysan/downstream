// Geometry for the speed charts: a fixed 60-second window, newest sample at
// the right edge, drawn into a width × height box with y = 0 at the bottom.

/** Samples in Status.speedHistory: one per second for the last minute. */
export const SPEED_WINDOW = 60

const MB = 1024 * 1024

/** Rounds up to 1, 2, 2.5 or 5 × 10^n so axis ticks read as clean numbers. */
function niceCeil(value: number): number {
  if (value <= 0) {
    return 1
  }
  const exp = 10 ** Math.floor(Math.log10(value))
  for (const step of [1, 2, 2.5, 5]) {
    if (step * exp >= value) {
      return step * exp
    }
  }
  return 10 * exp
}

/**
 * Top of the y scale in bytes per second: the peak or the speed limit,
 * whichever is higher, rounded-part up to a clean number of MB/s.
 */
export function speedScaleMax(samples: readonly number[], limit: number | null): number {
  const top = Math.max(0, limit ?? 0, ...samples)
  return niceCeil((top * 1.05) / MB) * MB
}

/** X position of sample i out of n, so the last sample sits at the right edge. */
export function sampleX(i: number, n: number, width: number): number {
  return ((SPEED_WINDOW - n + i) / (SPEED_WINDOW - 1)) * width
}

export function valueY(value: number, max: number, height: number): number {
  return height - (Math.min(Math.max(value, 0), max) / max) * height
}

function points(samples: readonly number[], max: number, width: number, height: number) {
  return samples.map((v, i) => {
    const x = sampleX(i, samples.length, width)
    const y = valueY(v, max, height)
    return `${x.toFixed(2)} ${y.toFixed(2)}`
  })
}

export function linePath(
  samples: readonly number[],
  max: number,
  width: number,
  height: number,
): string {
  if (samples.length === 0) {
    return ''
  }
  return `M${points(samples, max, width, height).join(' L')}`
}

export function areaPath(
  samples: readonly number[],
  max: number,
  width: number,
  height: number,
): string {
  if (samples.length === 0) {
    return ''
  }
  const first = sampleX(0, samples.length, width).toFixed(2)
  return `${linePath(samples, max, width, height)} L${width.toFixed(2)} ${String(height)} L${first} ${String(height)} Z`
}

export function speedSummary(samples: readonly number[]): { average: number; peak: number } {
  if (samples.length === 0) {
    return { average: 0, peak: 0 }
  }
  const total = samples.reduce((sum, v) => sum + v, 0)
  return { average: total / samples.length, peak: Math.max(...samples) }
}
