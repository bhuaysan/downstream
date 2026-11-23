// Scene-style release names and the attributes behind them.

import type { ReleaseInfo } from '../types'
import { GB, MB, type Rng } from './rng'

export interface Variant {
  resolution: string
  source: string
  codec: string
  hdr: string | null
  audio: string
  group: string
  tag: string | null
}

export const GROUPS = [
  'NTb',
  'FLUX',
  'CAKES',
  'GGEZ',
  'TEPES',
  'KiNGS',
  'playWEB',
  'SuccessfulCrab',
  'BAE',
  'EDITH',
]
export const RESOLUTIONS = ['720p', '1080p', '2160p']
const AUDIO = ['DDP5.1', 'DD5.1', 'AAC2.0', 'DTS-HD.MA.5.1', 'TrueHD.Atmos.7.1', 'AC3']
const SERVICES = ['AMZN', 'NF', 'DSNP', 'ATVP', 'MAX']

export function randomVariant(rng: Rng, kind: 'tv' | 'movie'): Variant {
  const resolution = rng.pick(['720p', '1080p', '1080p', '1080p', '2160p'])
  const source =
    kind === 'movie' && resolution !== '720p'
      ? rng.pick(['BluRay', 'BluRay', 'Remux', 'WEB-DL'])
      : rng.pick(['WEB-DL', 'WEB-DL', 'WEBRip', 'HDTV'])
  const uhd = resolution === '2160p'
  return {
    resolution,
    source,
    codec: uhd || source === 'Remux' ? rng.pick(['H.265', 'x265']) : rng.pick(['H.264', 'x264']),
    hdr: uhd ? rng.pick(['HDR10', 'DV', 'HDR10+', 'HDR10']) : null,
    audio: source === 'Remux' ? 'TrueHD.Atmos.7.1' : rng.pick(AUDIO),
    group: rng.pick(GROUPS),
    tag: rng.pick([null, null, null, null, 'PROPER', 'REPACK', 'iNTERNAL']),
  }
}

export function releaseInfo(
  v: Variant,
  ctx: { season?: number; episode?: number; year?: number },
): ReleaseInfo {
  return {
    resolution: v.resolution,
    source: v.source,
    codec: v.codec,
    hdr: v.hdr,
    audio: v.audio,
    group: v.group,
    season: ctx.season ?? null,
    episode: ctx.episode ?? null,
    year: ctx.year ?? null,
  }
}

const two = (n: number) => String(n).padStart(2, '0')

export function buildName(
  title: string,
  ctx: { season?: number; episode?: number; year?: number; pack?: boolean },
  v: Variant,
  rng: Rng,
): string {
  let marker = ''
  if (ctx.season !== undefined) {
    marker =
      ctx.episode === undefined
        ? `S${two(ctx.season)}${ctx.pack ? '.COMPLETE' : ''}`
        : `S${two(ctx.season)}E${two(ctx.episode)}`
  } else if (ctx.year !== undefined) {
    marker = String(ctx.year)
  }
  const service = v.source === 'WEB-DL' && rng.chance(0.6) ? rng.pick(SERVICES) : null
  const source = v.source === 'Remux' ? 'BluRay.REMUX' : v.source
  const parts = [title, marker, v.tag, v.resolution, service, source, v.hdr, v.audio, v.codec]
  const body = parts.filter((p): p is string => p !== null && p !== '').join('.')
  return `${body}-${v.group}`
}

export function sizeFor(rng: Rng, v: Variant, kind: 'tv' | 'movie'): number {
  const base = { '720p': 0.9, '1080p': 2.2, '2160p': 7 }[v.resolution] ?? 2
  const factor = (kind === 'movie' ? 2.8 : 1) * (v.source === 'Remux' ? 6 : 1)
  return Math.round(base * factor * rng.float(0.7, 1.4) * GB)
}

// --- Fixtures for the queue and history -------------------------------------

export type CatalogKind = 'episode' | 'season' | 'movie' | 'music' | 'book'

const SHOWS = [
  'The Expanse',
  'Severance',
  'Slow Horses',
  'Andor',
  'Foundation',
  'Silo',
  'Shogun',
  'Fallout',
  'The Bear',
  'Reacher',
]
const MOVIES = [
  'Dune Part Two',
  'Oppenheimer',
  'Blade Runner 2049',
  'Arrival',
  'Mad Max Fury Road',
  'Past Lives',
  'Civil War',
  'The Zone of Interest',
]
const ARTISTS = [
  ['Khruangbin', 'A La Sala'],
  ['Floating Points', 'Cascade'],
  ['Little Simz', 'Sometimes I Might Be Introvert'],
  ['Bonobo', 'Fragments'],
]
const BOOKS = [
  ['Becky Chambers', 'The Long Way to a Small Angry Planet', 2015],
  ['Ted Chiang', 'Exhalation', 2019],
  ['Martha Wells', 'All Systems Red', 2017],
] as const

export interface CatalogRelease {
  name: string
  category: string
  sizeBytes: number
  kind: CatalogKind
}

export function catalogRelease(rng: Rng, index: number): CatalogRelease {
  const dotted = (text: string) => text.replace(/[^A-Za-z0-9]+/g, '.')
  const roll = index % 10
  if (roll === 7) {
    const [artist = '', album = ''] = rng.pick(ARTISTS)
    const year = rng.int(2019, 2024)
    return {
      name: `${dotted(artist)}-${dotted(album)}-WEB-${String(year)}-${rng.pick(GROUPS)}`,
      category: 'Music',
      sizeBytes: Math.round(rng.float(90, 380) * MB),
      kind: 'music',
    }
  }
  if (roll === 9) {
    const [author, title, year] = rng.pick(BOOKS)
    return {
      name: `${author} - ${title} (${String(year)}) (Retail) (EPUB)`,
      category: 'Books',
      sizeBytes: Math.round(rng.float(0.8, 18) * MB),
      kind: 'book',
    }
  }
  if (roll === 3 || roll === 6) {
    const year = rng.int(2014, 2024)
    const v = randomVariant(rng, 'movie')
    return {
      name: buildName(dotted(rng.pick(MOVIES)), { year }, v, rng),
      category: 'Movies',
      sizeBytes: sizeFor(rng, v, 'movie'),
      kind: 'movie',
    }
  }
  const title = dotted(rng.pick(SHOWS))
  const v = randomVariant(rng, 'tv')
  const season = rng.int(1, 5)
  if (roll === 4) {
    return {
      name: buildName(title, { season, pack: true }, v, rng),
      category: 'TV',
      sizeBytes: sizeFor(rng, v, 'tv') * rng.int(8, 10),
      kind: 'season',
    }
  }
  return {
    name: buildName(title, { season, episode: rng.int(1, 12) }, v, rng),
    category: roll === 8 ? 'Default' : 'TV',
    sizeBytes: sizeFor(rng, v, 'tv'),
    kind: 'episode',
  }
}
