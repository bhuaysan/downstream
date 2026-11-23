/** Id of the search page's query field, so the "/" shortcut can focus it. */
export const queryInputId = 'search-query'

/**
 * Focuses the query field. When the search page is not rendered yet (the
 * shortcut came from another page), it retries for a few frames.
 */
export function focusQueryInput(framesLeft = 20) {
  const el = document.getElementById(queryInputId)
  if (el instanceof HTMLInputElement) {
    el.focus()
    el.select()
  } else if (framesLeft > 0) {
    requestAnimationFrame(() => {
      focusQueryInput(framesLeft - 1)
    })
  }
}
