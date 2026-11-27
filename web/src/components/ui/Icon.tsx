import type { SVGProps } from 'react'

// A small authored icon set: 16 px grid, 1.5 px stroke, round caps.
// Add a path here when a screen needs a new icon; no icon package.
const paths = {
  search: 'M7 12.5a5.5 5.5 0 1 0 0-11 5.5 5.5 0 0 0 0 11ZM11 11l3.5 3.5',
  pause: 'M5.5 3v10M10.5 3v10',
  play: 'M4.5 2.75v10.5L13 8 4.5 2.75Z',
  close: 'M3.5 3.5l9 9M12.5 3.5l-9 9',
  check: 'M3 8.5l3.25 3.25L13 5',
  chevronDown: 'M4 6l4 4 4-4',
  chevronRight: 'M6 4l4 4-4 4',
  chevronUp: 'M4 10l4-4 4 4',
  queue: 'M8 2.75v7.25M5 7l3 3 3-3M3.25 13h9.5',
  clock: 'M2.5 8a5.5 5.5 0 1 0 11 0a5.5 5.5 0 1 0 -11 0M8 5v3l2 1.25',
  sliders:
    'M2.5 4.5h6m2.75 0h2.25M2.5 8h2m2.75 0h6.25M2.5 11.5h7.25m2.75 0h1M8.5 4.5a1.4 1.4 0 1 0 2.8 0a1.4 1.4 0 1 0 -2.8 0M4.5 8a1.4 1.4 0 1 0 2.8 0a1.4 1.4 0 1 0 -2.8 0M9.7 11.5a1.4 1.4 0 1 0 2.8 0a1.4 1.4 0 1 0 -2.8 0',
  plus: 'M8 3v10M3 8h10',
  upload: 'M8 10.5V2.5M4.75 5.5 8 2.25l3.25 3.25M2.5 10v3.5h11V10',
  arrowUp: 'M8 13V3M4 7l4-4 4 4',
  arrowDown: 'M8 3v10M4 9l4 4 4-4',
  trash: 'M2.5 4h11M6.5 4V2.5h3V4M4 4l.75 9.5h6.5L12 4',
  retry: 'M13 8a5 5 0 1 1-1.46-3.54M13 2.5V5h-2.5',
  alert: 'M8 2 1.75 13.5h12.5L8 2ZM8 6.5v3.25M8 11.75v.01',
  info: 'M8 14.5a6.5 6.5 0 1 0 0-13 6.5 6.5 0 0 0 0 13ZM8 7.25v4M8 4.75v.01',
  sun: 'M8 11a3 3 0 1 0 0-6 3 3 0 0 0 0 6ZM8 1v1.5M8 13.5V15M1 8h1.5M13.5 8H15M3.05 3.05l1.06 1.06M11.89 11.89l1.06 1.06M3.05 12.95l1.06-1.06M11.89 4.11l1.06-1.06',
  moon: 'M13.5 9.5A5.75 5.75 0 0 1 6.5 2.5a5.75 5.75 0 1 0 7 7Z',
  monitor: 'M2 3h12v8H2V3ZM5.5 14h5M8 11v3',
  folder: 'M1.75 3.5h4.5l1.5 1.5h6.5v7.5H1.75V3.5Z',
  more: 'M3.5 8h.01M8 8h.01M12.5 8h.01',
  copy: 'M5.5 5.5h8v8h-8v-8ZM10.5 5.5v-3h-8v8h3',
  back: 'M13 8H3M7 4 3 8l4 4',
  eye: 'M1.75 8S4 3.75 8 3.75 14.25 8 14.25 8 12 12.25 8 12.25 1.75 8 1.75 8ZM6.25 8a1.75 1.75 0 1 0 3.5 0a1.75 1.75 0 1 0 -3.5 0',
  eyeOff:
    'M1.75 8S4 3.75 8 3.75 14.25 8 14.25 8 12 12.25 8 12.25 1.75 8 1.75 8ZM6.25 8a1.75 1.75 0 1 0 3.5 0a1.75 1.75 0 1 0 -3.5 0M2.5 13.5l11-11',
} as const

export type IconName = keyof typeof paths

interface Props extends SVGProps<SVGSVGElement> {
  name: IconName
  size?: number
}

export function Icon({ name, size = 16, ...rest }: Props) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
      {...rest}
    >
      <path d={paths[name]} />
    </svg>
  )
}
