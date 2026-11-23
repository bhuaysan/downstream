import { Fragment, type ReactNode } from 'react'

/**
 * Release names have no spaces, so they would break mid-word on narrow
 * screens. This lets them break after dots, dashes and underscores instead.
 */
export function breakName(name: string): ReactNode {
  return name.split(/(?<=[._-])/).map((part, i) => (
    <Fragment key={i}>
      {i > 0 && <wbr />}
      {part}
    </Fragment>
  ))
}
