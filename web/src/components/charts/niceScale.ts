/**
 * A round upper bound and tick step for byte values: multiples of 1, 2 or 5
 * of a binary unit (KB, MB, GB, TB), so the labels read "50 GB", not "47.7 GB".
 */
export function niceByteScale(max: number, lines = 4): { top: number; step: number } {
  if (max <= 0) {
    return { top: lines, step: 1 }
  }
  const unit = 1024 ** Math.max(0, Math.floor(Math.log(max) / Math.log(1024)))
  const raw = max / unit / lines
  const magnitude = 10 ** Math.floor(Math.log10(raw))
  const factor = [1, 2, 5, 10].find((f) => f * magnitude >= raw) ?? 10
  const step = factor * magnitude * unit
  return { top: Math.ceil(max / step) * step, step }
}
