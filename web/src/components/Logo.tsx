/**
 * The mark: two chevrons pointing down, mid above frost, like the steps of a
 * depth band. Drawn in tokens, so it follows the theme; the favicon
 * (`public/favicon.svg`) is the same mark on a deep tile in Fjord colours.
 */
export function Logo({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      aria-hidden="true"
      className={className}
      fill="none"
      strokeWidth="3"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M5 4.5l7 7 7-7" stroke="var(--mid)" />
      <path d="M5 12.5l7 7 7-7" stroke="var(--frost)" />
    </svg>
  )
}
