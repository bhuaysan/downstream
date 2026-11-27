import type { ReactNode } from 'react'

export function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="mb-2 text-label font-medium text-mute">{title}</h3>
      {children}
    </section>
  )
}
