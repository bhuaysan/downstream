// Builds JobDetail for any queue or history id from the job itself.

import type {
  HistoryItem,
  Job,
  JobDetail,
  JobFile,
  JobSource,
  JobState,
  StageLogEntry,
  StageTiming,
} from '../types'
import { makeJob } from './queueFixtures'
import { createRng, hashString, KB, MB } from './rng'
import type { MockState } from './state'

const pipeline: JobState[] = ['downloading', 'verifying', 'repairing', 'extracting', 'cleaning']

function jobFromHistory(item: HistoryItem, source: JobSource): Job {
  const failedRepair = item.failedStage === 'repairing'
  return makeJob(item.id, {
    name: item.name,
    category: item.category,
    sizeBytes: item.sizeBytes,
    state: item.status,
    source,
    doneBytes:
      item.failedStage === 'downloading' ? Math.round(item.sizeBytes * 0.7) : item.sizeBytes,
    missingArticles: failedRepair ? 2310 : 0,
    addedAt: new Date(Date.parse(item.finishedAt) - item.durationSeconds * 1000).toISOString(),
  })
}

function buildFiles(job: Job): JobFile[] {
  const fraction = job.sizeBytes === 0 ? 0 : job.doneBytes / job.sizeBytes
  const par2Total = job.sizeBytes * 0.07
  const dataTotal = job.sizeBytes - par2Total
  const count = Math.max(1, Math.min(40, Math.ceil(dataTotal / (100 * MB))))
  const each = dataTotal / count
  const files: JobFile[] = []
  for (let i = 0; i < count; i++) {
    const name =
      count === 1 ? `${job.name}.rar` : `${job.name}.part${String(i + 1).padStart(2, '0')}.rar`
    const done = Math.min(each, Math.max(0, dataTotal * fraction - i * each))
    files.push({
      name,
      sizeBytes: Math.round(each),
      doneBytes: Math.round(done),
      kind: 'data',
      heldBack: false,
    })
  }
  files.push({
    name: `${job.name}.par2`,
    sizeBytes: 40 * KB,
    doneBytes: fraction > 0 ? 40 * KB : 0,
    kind: 'par2',
    heldBack: false,
  })
  const blocks = [1, 2, 4, 8, 16, 32, 64]
  const blockTotal = blocks.reduce((a, b) => a + b, 0)
  const needsRepair = job.missingArticles > 0 && fraction >= 1
  blocks.forEach((n, i) => {
    const size = Math.round((par2Total * n) / blockTotal)
    const fetched = needsRepair && i < 3
    files.push({
      name: `${job.name}.vol${String(blocks.slice(0, i).reduce((a, b) => a + b, 0)).padStart(3, '0')}+${String(n).padStart(2, '0')}.par2`,
      sizeBytes: size,
      doneBytes: fetched ? size : 0,
      kind: 'par2-recovery',
      heldBack: !fetched,
    })
  })
  return files
}

function stageList(job: Job, endStage: JobState | null): JobState[] {
  const end = endStage ?? job.state
  const last = pipeline.indexOf(end)
  if (last < 0) {
    return job.state === 'completed' ? pipeline.filter((s) => s !== 'repairing') : []
  }
  return pipeline
    .slice(0, last + 1)
    .filter((s) => s !== 'repairing' || job.missingArticles > 0 || end === 'repairing')
}

/**
 * Stage times. A stage the simulation moved the job into starts when it
 * did (`starts`) and, once closed, lasts until the next one started. The
 * others get made-up durations: back to back from when the job was added,
 * or, before a recorded stage, ending when that stage started.
 */
function buildStages(
  job: Job,
  item: HistoryItem | null,
  starts: Partial<Record<JobState, string>>,
): StageTiming[] {
  const stages = stageList(job, item?.failedStage ?? null)
  const finished = item !== null
  const fakeDuration = (stage: JobState) =>
    Math.round((stage === 'downloading' ? 0.7 : 0.1) * (item?.durationSeconds ?? 600) + 4)
  const recorded = stages.map((stage) => {
    const at = starts[stage]
    return at === undefined ? undefined : Date.parse(at)
  })
  const begins: number[] = []
  let at = Date.parse(job.addedAt)
  for (const [i, stage] of stages.entries()) {
    at = recorded[i] ?? at
    begins.push(at)
    at += fakeDuration(stage) * 1000
  }
  for (let i = stages.length - 2; i >= 0; i--) {
    const stage = stages[i]
    const next = begins[i + 1]
    if (stage !== undefined && next !== undefined && recorded[i] === undefined) {
      begins[i] = Math.min(begins[i] ?? next, next - fakeDuration(stage) * 1000)
    }
  }
  return stages.map((stage, i) => {
    const begin = begins[i] ?? at
    const next = begins[i + 1]
    const open = !finished && i === stages.length - 1
    const duration = open
      ? null
      : next === undefined || recorded[i] === undefined
        ? fakeDuration(stage)
        : Math.max(0, Math.round((next - begin) / 1000))
    return { stage, startedAt: new Date(begin).toISOString(), durationSeconds: duration }
  })
}

function buildLog(job: Job, stages: StageTiming[], item: HistoryItem | null): StageLogEntry[] {
  const lines: Record<string, string> = {
    downloading: `Downloading ${String(job.totalArticles)} articles from 2 servers.`,
    verifying: 'Checking files against the par2 index.',
    repairing: 'Repairing damaged files from recovery blocks.',
    extracting: 'Unpacking archives.',
    cleaning: 'Removing par2 files and archives.',
  }
  const log: StageLogEntry[] = stages.map((s) => ({
    at: s.startedAt,
    stage: s.stage,
    level: 'info',
    message: lines[s.stage] ?? s.stage,
  }))
  if (job.missingArticles > 0) {
    log.splice(1, 0, {
      at: stages[0]?.startedAt ?? job.addedAt,
      stage: 'downloading',
      level: 'warn',
      message: `${job.missingArticles.toLocaleString('en')} articles are missing on every server; par2 will repair what it can.`,
    })
  }
  if (item?.failureReason && item.failedStage) {
    log.push({
      at: item.finishedAt,
      stage: item.failedStage,
      level: 'error',
      message: item.failureReason,
    })
  }
  return log
}

export function buildJobDetail(state: MockState, id: string): JobDetail | null {
  const queued = state.jobs.find((j) => j.id === id)
  const item = queued ? null : (state.history.find((h) => h.id === id) ?? null)
  const job =
    queued ?? (item ? jobFromHistory(item, state.historySources.get(item.id) ?? 'search') : null)
  if (!job) {
    return null
  }
  const rng = createRng(hashString(id))
  const articlesDone = Math.round((job.doneBytes / Math.max(1, job.sizeBytes)) * job.totalArticles)
  const backup = Math.min(articlesDone, rng.int(180, 640))
  const servers = [
    {
      serverId: 'srv-eweka',
      serverName: 'Eweka',
      articles: articlesDone - backup,
      bytes: (articlesDone - backup) * 500 * KB,
    },
    {
      serverId: 'srv-blocknews',
      serverName: 'Blocknews',
      articles: backup,
      bytes: backup * 500 * KB,
    },
  ]
  const stages = buildStages(job, item, queued ? (state.stageStarts.get(id) ?? {}) : {})
  return {
    job,
    files: buildFiles(job),
    servers,
    stages,
    log: buildLog(job, stages, item),
    outputPath: item?.outputPath ?? null,
    failureReason: item?.failureReason ?? null,
    failureOutput: item ? (state.failureOutput.get(item.id) ?? null) : null,
    retryStages: item?.retryStages ?? [],
  }
}
