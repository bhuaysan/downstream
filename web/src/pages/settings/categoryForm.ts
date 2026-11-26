import type { Category, CategoryInput } from '../../api/types'

export interface CategoryDraft {
  name: string
  folder: string
  /** Comma-separated Newznab category ids. */
  ids: string
  postProcess: boolean
}

export type CategoryField = 'name' | 'folder' | 'ids'

export function draftFromCategory(c: Category | null): CategoryDraft {
  return {
    name: c?.name ?? '',
    folder: c?.folder ?? '',
    ids: c?.indexerCategories.join(', ') ?? '',
    postProcess: c?.postProcess ?? true,
  }
}

function tokens(ids: string): string[] {
  return ids
    .split(/[\s,]+/)
    .map((t) => t.trim())
    .filter((t) => t !== '')
}

/** Valid ids only, without repeats. */
export function parseIds(ids: string): number[] {
  const valid = tokens(ids).filter((t) => /^\d{1,6}$/.test(t))
  return [...new Set(valid.map(Number))]
}

// The top-level Newznab categories, to name the ids a user types.
const roots: Record<number, string> = {
  1000: 'Console',
  2000: 'Movies',
  3000: 'Audio',
  4000: 'PC',
  5000: 'TV',
  6000: 'XXX',
  7000: 'Books',
  8000: 'Other',
}

export function idGroup(id: number): string | undefined {
  return roots[Math.floor(id / 1000) * 1000]
}

// A duplicate name (409) and a folder that leaves the completed folder
// (400) are checked by the daemon; its message is shown at the form.
export function validateCategory(d: CategoryDraft) {
  const errors: Partial<Record<CategoryField, string>> = {}
  if (d.name.trim() === '') {
    errors.name = 'Give the category a name.'
  }
  const folder = d.folder.trim()
  if (/^([/\\]|[A-Za-z]:)/.test(folder)) {
    errors.folder = 'Use a folder inside the completed folder, without a leading /.'
  }
  const bad = tokens(d.ids).find((t) => !/^\d{1,6}$/.test(t))
  if (bad !== undefined) {
    errors.ids = `"${bad}" is not a category number. Use numbers like 5000, 5040.`
  }
  return errors
}

export function categoryInput(d: CategoryDraft): CategoryInput {
  return {
    name: d.name.trim(),
    folder: d.folder.trim(),
    indexerCategories: parseIds(d.ids),
    postProcess: d.postProcess,
  }
}
