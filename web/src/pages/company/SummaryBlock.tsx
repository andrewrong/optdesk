// The top block: the tags, the conclusion sentence and the three small cards. A card with no value says why.
import type { Summary, Tag } from '@/generated/company_page.v1'

const tones: Record<Tag['tone'], string> = {
  good: 'bg-success/10 text-success',
  info: 'bg-primary/10 text-primary',
  warn: 'bg-warn/10 text-warn',
  bad: 'bg-down/10 text-down',
}

export function SummaryBlock({ summary }: { summary: Summary }) {
  return (
    <section data-block="summary" className="flex flex-col gap-3 rounded-xl border border-border bg-card p-5">
      <div className="flex flex-wrap gap-2">
        {summary.tags.map((t) => (
          <span key={t.text} data-tag className={`rounded-md px-2 py-0.5 text-sm font-semibold ${tones[t.tone]}`}>
            {t.text}
          </span>
        ))}
      </div>
      <p data-conclusion className="text-[1.25rem] leading-normal font-semibold">
        {summary.sentence}
      </p>
      <div className="grid gap-3 sm:grid-cols-3">
        {summary.cards.map((c) => (
          <div key={c.key} data-card={c.key} className="flex flex-col gap-0.5 rounded-lg bg-muted p-3.5">
            <div className="text-sm text-muted-foreground">{c.label}</div>
            <div className="text-[1.625rem] leading-snug font-bold">{c.value || '—'}</div>
            <div className="text-sm text-muted-foreground">{c.note}</div>
          </div>
        ))}
      </div>
    </section>
  )
}
