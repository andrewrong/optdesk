// The frame of the today page: one card per question, its answering sentence and, when the block has no data, why;
// the link below it and the footnote.
import type { ReactNode } from 'react'
import type { Link } from '@/generated/today_page.v1'

export function Card({
  name,
  head,
  children,
}: {
  name: string
  head: { title: string; sentence: string; reason: string }
  children?: ReactNode
}) {
  return (
    <section data-block={name} className="flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-card p-5">
      <div className="flex flex-col gap-1.5">
        <h3 className="text-[1.1875rem] leading-relaxed font-bold">{head.title}</h3>
        {head.sentence ? <p className="max-w-[46em] text-[1rem] leading-[1.5625rem]">{head.sentence}</p> : null}
        {head.reason ? (
          <p data-reason className="text-[1rem] leading-[1.5625rem] text-muted-foreground">
            {head.reason}
          </p>
        ) : null}
      </div>
      {children}
    </section>
  )
}

export function CardLink({ link }: { link: Link }) {
  return (
    <a href={link.path} className="self-start py-3 text-[0.875rem] text-primary hover:underline">
      {link.label} ›
    </a>
  )
}

export function Footnote({ text }: { text: string }) {
  return text ? <p className="text-[0.8125rem] leading-5 text-muted-foreground">{text}</p> : null
}

export const moveTones = { up: 'text-success', down: 'text-down', none: '' } as const
