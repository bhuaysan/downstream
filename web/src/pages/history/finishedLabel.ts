const time = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit' })
const day = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short' })
const year = new Intl.DateTimeFormat(undefined, {
  day: 'numeric',
  month: 'short',
  year: 'numeric',
})

/** When an entry finished: "Today 20:41", "Yesterday 22:05", "24 Nov 18:20". */
export function finishedLabel(iso: string, now: Date = new Date()): string {
  const at = new Date(iso)
  if (Number.isNaN(at.getTime())) {
    return ''
  }
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  // A calendar day back, not 24 hours: a daylight saving change makes one 23 or 25 hours long.
  const startOfYesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1).getTime()
  const clock = time.format(at)
  if (at.getTime() >= startOfToday) {
    return `Today ${clock}`
  }
  if (at.getTime() >= startOfYesterday) {
    return `Yesterday ${clock}`
  }
  const date = at.getFullYear() === now.getFullYear() ? day.format(at) : year.format(at)
  return `${date} ${clock}`
}
