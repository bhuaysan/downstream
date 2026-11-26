// The initial queue and history for the mock.

import type { HistoryItem, Job, JobSource, JobState } from '../types'
import { catalogRelease } from './releases'
import { retryStagesFor } from './retry'
import { createRng, GB, KB } from './rng'

const MIN = 60_000
const DAY = 24 * 60 * MIN
const sources: JobSource[] = ['search', 'search', 'upload', 'url', 'watch']

export function articlesFor(sizeBytes: number): number {
  return Math.max(1, Math.round(sizeBytes / (500 * KB)))
}

export function makeJob(
  id: string,
  over: Partial<Job> & Pick<Job, 'name' | 'category' | 'sizeBytes'>,
): Job {
  return {
    id,
    state: 'queued',
    position: 0,
    doneBytes: 0,
    speed: 0,
    etaSeconds: null,
    stageProgress: null,
    missingArticles: 0,
    totalArticles: articlesFor(over.sizeBytes),
    source: 'search',
    addedAt: new Date().toISOString(),
    pausedReason: null,
    ...over,
  }
}

export function buildQueue(now: number): Job[] {
  const rng = createRng(11)
  const jobs: Job[] = []
  for (let i = 0; i < 45; i++) {
    const release = catalogRelease(rng, i)
    const id = `job-${String(i + 1)}`
    const base = {
      name: release.name,
      category: release.category,
      sizeBytes: release.sizeBytes,
      position: i,
      source: sources[i % sources.length] ?? 'search',
      addedAt: new Date(now - (60 - i) * 4 * MIN).toISOString(),
    }
    if (i === 0) {
      const sizeBytes = 72 * GB
      jobs.push(
        makeJob(id, {
          ...base,
          name: 'Severance.S02.COMPLETE.2160p.ATVP.WEB-DL.DV.DDP5.1.H.265-NTb',
          category: 'TV',
          sizeBytes,
          state: 'downloading',
          doneBytes: Math.round(sizeBytes * 0.38),
          missingArticles: 1204,
          totalArticles: 152000,
        }),
      )
      continue
    }
    const post: Partial<Record<number, { state: JobState; progress: number }>> = {
      1: { state: 'verifying', progress: 0.55 },
      2: { state: 'extracting', progress: 0.3 },
    }
    const stage = post[i]
    jobs.push(
      makeJob(id, {
        ...base,
        state: stage?.state ?? (i === 6 ? 'paused' : 'queued'),
        doneBytes: stage ? release.sizeBytes : 0,
        stageProgress: stage?.progress ?? null,
      }),
    )
  }
  return jobs
}

const failures: { reason: string; stage: JobState; output: string }[] = [
  {
    reason: 'Repair failed: needs 140 more recovery blocks, none left on any server.',
    stage: 'repairing',
    output: [
      'Loading "release.par2".',
      'Loaded 38 new packets including 1 recovery packet',
      'There are 52 recoverable files and 0 other files.',
      'The block size used is 768000 bytes.',
      'Repair is required.',
      '12 file(s) are damaged.',
      'You have 1004 out of 1144 data blocks available.',
      'You have 600 recovery blocks available.',
      'Repair is not possible.',
      'You need 140 more recovery blocks to be able to repair.',
    ].join('\n'),
  },
  {
    reason: 'Archive needs a password',
    stage: 'extracting',
    output: [
      'UNRAR 7.00 freeware      Copyright (c) 1993-2024 Alexander Roshal',
      '',
      'Extracting from release.part01.rar',
      '',
      'Enter password (will not be echoed) for release.mkv:',
      'ERROR: no password given',
      'Total errors: 1',
    ].join('\n'),
  },
  {
    reason: 'Extract failed: CRC error in part 14',
    stage: 'extracting',
    output: [
      'UNRAR 7.00 freeware      Copyright (c) 1993-2024 Alexander Roshal',
      '',
      'Extracting from release.part13.rar',
      'Extracting  release.mkv                                  OK',
      'Extracting from release.part14.rar',
      'release.part14.rar: CRC failed in release.mkv. The file is corrupt',
      'Total errors: 1',
    ].join('\n'),
  },
  {
    reason: 'Download failed: most articles are missing on every server.',
    stage: 'downloading',
    output:
      'segment 88123: 430 No such article (Eweka)\nsegment 88123: 430 No such article (Blocknews)',
  },
]

const failedAt = new Set([3, 14, 27, 41, 58, 73, 90, 112])

export function buildHistory(now: number): {
  items: HistoryItem[]
  failureOutput: Map<string, string>
  sources: Map<string, JobSource>
} {
  const rng = createRng(29)
  const failureOutput = new Map<string, string>()
  const historySources = new Map<string, JobSource>()
  const items: HistoryItem[] = []
  let failureIndex = 0
  for (let i = 0; i < 120; i++) {
    const release = catalogRelease(rng, i + 3)
    const id = `job-h${String(i + 1)}`
    historySources.set(id, sources[i % sources.length] ?? 'search')
    const finishedAt = new Date(now - (i + rng.float(0.2, 0.9)) * ((30 * DAY) / 120)).toISOString()
    const base = {
      id,
      name: release.name,
      category: release.category,
      sizeBytes: release.sizeBytes,
      finishedAt,
      durationSeconds: rng.int(180, 5400),
    }
    if (failedAt.has(i)) {
      const failure = failures[failureIndex++ % failures.length]
      if (failure) {
        failureOutput.set(id, failure.output)
        items.push({
          ...base,
          status: 'failed',
          outputPath: null,
          failureReason: failure.reason,
          failedStage: failure.stage,
          retryStages: retryStagesFor('failed', failure.stage),
        })
        continue
      }
    }
    items.push({
      ...base,
      status: 'completed',
      outputPath: `/downloads/complete/${release.category}/${release.name}`,
      failureReason: null,
      failedStage: null,
      retryStages: [],
    })
  }
  return { items, failureOutput, sources: historySources }
}
