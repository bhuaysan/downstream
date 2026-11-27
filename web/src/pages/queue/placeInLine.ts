import type { Job } from '../../api/types'

/** "next in line", "3rd in line": where a queued job waits among the queued ones. */
export function placeInLine(job: Job, jobs: readonly Job[]): string {
  const ahead = jobs.filter((j) => j.state === 'queued' && j.position < job.position).length
  if (ahead === 0) {
    return 'next in line'
  }
  const n = ahead + 1
  const teen = n % 100 >= 11 && n % 100 <= 13
  return `${String(n)}${teen ? 'th' : (['th', 'st', 'nd', 'rd'][n % 10] ?? 'th')} in line`
}
