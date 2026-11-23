interface Props {
  title: string
  description: string
}

export function PagePlaceholder({ title, description }: Props) {
  return (
    <section>
      <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
      <p className="mt-2 text-sm text-zinc-500 dark:text-zinc-400">{description}</p>
    </section>
  )
}
