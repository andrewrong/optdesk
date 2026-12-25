// One block of the company page: a card with its question, the answering sentence and, when the block has no data, why.
import type { ReactNode } from 'react'

export function Section({
  name,
  title,
  sentence,
  reason,
  children,
}: {
  name: string
  title: string
  sentence?: string
  reason?: string
  children?: ReactNode
}) {
  return (
    <section data-block={name} className="flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-card p-5">
      <div className="flex flex-col gap-1.5">
        <h2 className="text-[1.1875rem] leading-relaxed font-bold">{title}</h2>
        {sentence ? <p className="max-w-[46em] text-[1rem] leading-relaxed">{sentence}</p> : null}
        {reason ? (
          <p data-reason className="text-[1rem] leading-relaxed text-muted-foreground">
            {reason}
          </p>
        ) : null}
      </div>
      {children}
    </section>
  )
}

export function BlockLink({ link }: { link: { label: string; path: string } | null }) {
  return link === null ? null : (
    <a href={link.path} className="self-start py-2 text-sm text-primary hover:underline">
      {link.label} ›
    </a>
  )
}
