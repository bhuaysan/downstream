/**
 * The chart series tones (DESIGN.md, Charts). Frost is never one of them.
 * Tailwind reads class names as whole strings, so each tone lists both.
 */
export type SeriesTone = 'mid' | 'far' | 'ink-2' | 'edge' | 'fail'

export const toneFill: Record<SeriesTone, string> = {
  mid: 'fill-mid',
  far: 'fill-far',
  'ink-2': 'fill-ink-2',
  edge: 'fill-edge',
  fail: 'fill-fail',
}

export const toneBg: Record<SeriesTone, string> = {
  mid: 'bg-mid',
  far: 'bg-far',
  'ink-2': 'bg-ink-2',
  edge: 'bg-edge',
  fail: 'bg-fail',
}
