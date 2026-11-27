interface Props {
  title: string
  description: string
}

export function PagePlaceholder({ title, description }: Props) {
  return (
    <section>
      <h1 className="text-title font-semibold tracking-tight">{title}</h1>
      <p className="mt-2 text-small text-mute">{description}</p>
    </section>
  )
}
