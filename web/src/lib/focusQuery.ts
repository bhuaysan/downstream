/** Id of the search page's query field, so the "/" shortcut can focus it. */
export const queryInputId = 'search-query'

/**
 * Focuses the query field. When the search page is not rendered yet (the
 * shortcut came from another page) or cannot take focus yet (the queue
 * sheet is closing and the page is still inert), it retries for a few frames.
 */
export function focusQueryInput(framesLeft = 20) {
  const el = document.getElementById(queryInputId)
  if (el instanceof HTMLInputElement) {
    el.focus()
    el.select()
  }
  if (document.activeElement !== el && framesLeft > 0) {
    requestAnimationFrame(() => {
      focusQueryInput(framesLeft - 1)
    })
  }
}
