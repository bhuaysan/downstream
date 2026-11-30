import type { JobState, Status, StatusWarning } from '../types'
import { GB } from './rng'
import type { MockContext, MockState } from './state'

export const activeStates: readonly JobState[] = [
  'downloading',
  'verifying',
  'repairing',
  'extracting',
  'cleaning',
]

function gb(bytes: number): string {
  return `${(bytes / GB).toFixed(1)} GB`
}

const DGB = 1_000_000_000

/**
 * docs/block-accounts.md "Sizes in messages": decimal GB below 1 TB, else
 * TB; one decimal below 10 of the unit, whole numbers above; no ".0".
 */
export function blockSize(bytes: number): string {
  const [value, unit] = bytes >= 1000 * DGB ? [bytes / (1000 * DGB), 'TB'] : [bytes / DGB, 'GB']
  const shown = value < 10 ? Math.round(value * 10) / 10 : Math.round(value)
  return `${String(shown)} ${unit}`
}

function quotaWarning(server: MockState['servers'][number]): StatusWarning | null {
  if (server.quotaBytes <= 0) {
    return null
  }
  const left = server.quotaBytes - server.quotaUsedBytes
  if (server.status === 'quota-used-up') {
    return {
      kind: 'server-quota-used-up',
      message: `${server.name} has used up its ${blockSize(server.quotaBytes)} block. Downloads go on with your other servers. Top up the block and update the amount in Settings.`,
      subjectId: server.id,
    }
  }
  if (left > 0 && left * 10 < server.quotaBytes) {
    return {
      kind: 'server-quota-low',
      message: `${server.name} has ${blockSize(left)} left of its ${blockSize(server.quotaBytes)} block.`,
      subjectId: server.id,
    }
  }
  return null
}

function warningsFor(state: MockState): StatusWarning[] {
  const warnings: StatusWarning[] = []
  const enabled = state.servers.filter((s) => s.enabled)
  if (enabled.length === 0) {
    warnings.push({
      kind: 'no-server',
      message: 'No news server configured. Add one in Settings to start downloading.',
      subjectId: null,
    })
  }
  const healthy = enabled.filter((s) => s.status === 'ok' || s.status === 'untested')
  for (const server of enabled) {
    const fallback =
      healthy.length > 0 ? 'Downloads use your other servers.' : 'Downloads are paused.'
    if (server.status === 'login-failed') {
      const hint =
        server.quotaBytes > 0
          ? ' If the block is used up, top it up and update the amount in Settings.'
          : ''
      warnings.push({
        kind: 'server-login-failed',
        message: `Login to ${server.name} failed. ${fallback}${hint}`,
        subjectId: server.id,
      })
    } else if (server.status === 'unreachable') {
      warnings.push({
        kind: 'server-unreachable',
        message: `${server.name} is unreachable. Trying again in 30 s. ${fallback}`,
        subjectId: server.id,
      })
    } else {
      const quota = quotaWarning(server)
      if (quota !== null) {
        warnings.push(quota)
      }
    }
  }
  for (const job of state.jobs) {
    if (job.pausedReason !== null) {
      // docs/api.md, Status: "<Name> was paused: its folder was removed
      // from the disk." The reason is a sentence; mid-sentence it starts
      // lowercase.
      const reason = job.pausedReason.charAt(0).toLowerCase() + job.pausedReason.slice(1)
      warnings.push({
        kind: 'job-paused',
        message: `${job.name} was paused: ${reason}`,
        subjectId: job.id,
      })
    }
  }
  if (state.freeBytes < 2 * GB) {
    warnings.push({
      kind: 'disk-full',
      message: `Downloads are paused: only ${gb(state.freeBytes)} is free on ${state.paths.incomplete.path}, and the current job needs about 8 GB.`,
      subjectId: null,
    })
  } else if (state.freeBytes < 20 * GB) {
    warnings.push({
      kind: 'disk-low',
      message: `Only ${gb(state.freeBytes)} free on ${state.paths.incomplete.path}.`,
      subjectId: null,
    })
  }
  return warnings
}

export function buildStatus(state: MockState): Status {
  const jobs = [...state.jobs].sort((a, b) => a.position - b.position)
  const speed = jobs.find((j) => j.state === 'downloading')?.speed ?? 0
  const left = jobs
    .filter((j) => j.state === 'downloading' || j.state === 'queued' || j.state === 'paused')
    .reduce((sum, j) => sum + (j.sizeBytes - j.doneBytes), 0)
  return {
    speed,
    paused: state.paused,
    speedLimit: state.downloads.speedLimit,
    jobsActive: jobs.filter((j) => activeStates.includes(j.state)).length,
    queueLeftBytes: left,
    etaSeconds: speed > 0 ? Math.round(left / speed) : null,
    currentStage: jobs.find((j) => activeStates.includes(j.state))?.state ?? null,
    downloadPath: state.paths.incomplete.path,
    freeBytes: state.freeBytes,
    warnings: warningsFor(state),
    speedHistory: [...state.speedHistory],
  }
}

export function emitStatus(ctx: MockContext): void {
  ctx.emit({ type: 'status', data: buildStatus(ctx.state) })
}
