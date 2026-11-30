// Formatting for sizes, speeds, ages and durations. Units follow the
// common Usenet convention of binary multiples shown as "GB".

const units = ['B', 'KB', 'MB', 'GB', 'TB'] as const

export function formatBytes(bytes: number): string {
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  const digits = unit === 0 ? 0 : value < 10 ? 2 : value < 100 ? 1 : 0
  return `${value.toFixed(digits)} ${units[unit] ?? 'B'}`
}

export function formatSpeed(bytesPerSecond: number): string {
  return `${formatBytes(bytesPerSecond)}/s`
}

/** Compact age: 45m, 5h, 12d, 3.2y. */
export function formatAge(iso: string, now: number = Date.now()): string {
  const minutes = Math.max(0, (now - Date.parse(iso)) / 60_000)
  if (minutes < 60) {
    return `${String(Math.round(minutes))}m`
  }
  const hours = minutes / 60
  if (hours < 24) {
    return `${String(Math.round(hours))}h`
  }
  const days = hours / 24
  if (days < 365) {
    return `${String(Math.round(days))}d`
  }
  return `${(days / 365).toFixed(1)}y`
}

/** 18 min, 2 h 05 min, 40 s. */
export function formatDuration(seconds: number): string {
  if (seconds < 60) {
    return `${String(Math.round(seconds))} s`
  }
  const minutes = Math.round(seconds / 60)
  if (minutes < 60) {
    return `${String(minutes)} min`
  }
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  return `${String(h)} h ${String(m).padStart(2, '0')} min`
}

/** Wall-clock time of a moment: "21:42" today, "26 Nov, 21:42" on another day. */
export function formatClock(ms: number, now: number = Date.now()): string {
  const at = new Date(ms)
  const sameDay = at.toDateString() === new Date(now).toDateString()
  return sameDay
    ? at.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
    : at.toLocaleString(undefined, {
        day: 'numeric',
        month: 'short',
        hour: '2-digit',
        minute: '2-digit',
      })
}

const DECIMAL_GB = 1_000_000_000

/**
 * Block sizes and server usage in decimal units, as news providers count
 * them (docs/block-accounts.md "Sizes in messages"): GB = 10⁹ bytes, TB from
 * 1000 GB; one decimal below 10 of the unit, whole numbers from 10 on, no
 * trailing ".0". "0.4 GB", "38 GB", "1.5 TB". Above 0 but under 0.05 GB is
 * "< 0.1 GB", so a little use does not read as none.
 */
export function formatBlockSize(bytes: number): string {
  if (bytes > 0 && bytes < DECIMAL_GB / 20) {
    return '< 0.1 GB'
  }
  const tb = bytes >= 1000 * DECIMAL_GB
  const value = bytes / (tb ? 1000 * DECIMAL_GB : DECIMAL_GB)
  const shown = value < 10 ? Math.round(value * 10) / 10 : Math.round(value)
  // 999.6 GB rounds up to "1000 GB"; say "1 TB" instead.
  if (!tb && shown >= 1000) {
    return '1 TB'
  }
  return `${String(shown)} ${tb ? 'TB' : 'GB'}`
}
