// How much I hold and what the sold puts would add: one bar of the family net per case. Widths are payload percentages.
import type { Position } from '@/generated/company_page.v1'
import { Section } from './Section'

export function PositionBlock({ position }: { position: Position }) {
  return (
    <Section name="position" title={position.title} sentence={position.sentence} reason={position.reason}>
      {position.bars.map((b) => (
        <div key={b.key} data-share={b.key} className="flex flex-col gap-1.5">
          <div className="flex justify-between gap-3 text-[0.90625rem]">
            <span>{b.label}</span>
            <b>{b.text}</b>
          </div>
          <div className="flex h-8 overflow-hidden rounded-lg bg-muted">
            <div className="bg-primary" style={{ width: `${b.stock}%` }} />
            {b.added ? <div className="bg-primary/50" style={{ width: `${b.added}%` }} /> : null}
          </div>
        </div>
      ))}
      {position.footnote ? <div className="text-sm text-muted-foreground">{position.footnote}</div> : null}
      {position.notes.map((n) => (
        <div key={n} className="text-sm text-muted-foreground">
          {n}
        </div>
      ))}
    </Section>
  )
}
