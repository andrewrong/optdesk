// Another way to value it: one bar per case, the owner's fair price and the close.
import type { Cash, CashRow } from '@/generated/company_page.v1'
import { Section } from './Section'

const barTones: Record<CashRow['key'], string> = {
  conservative: 'bg-primary/30',
  neutral: 'bg-primary/50',
  optimistic: 'bg-primary/30',
  fair: 'bg-success/50',
  close: 'bg-foreground',
}

export function CashBlock({ cash }: { cash: Cash }) {
  return (
    <Section name="cash" title={cash.title} sentence={cash.sentence} reason={cash.reason}>
      {cash.rows.length > 0 ? (
        <div className="flex flex-col gap-3">
          {cash.rows.map((r) => (
            <div key={r.key} data-cash={r.key} className="flex flex-col gap-1">
              <div className="flex justify-between gap-2.5 text-[0.90625rem]">
                <span>
                  <b>{r.name}</b> <span className="text-muted-foreground">{r.note}</span>
                </span>
                <b>{r.value}</b>
              </div>
              <div className="h-4 rounded bg-muted">
                <div className={`h-4 rounded ${barTones[r.key]}`} style={{ width: `${r.width}%` }} />
              </div>
            </div>
          ))}
        </div>
      ) : null}
      {cash.footnote ? <div className="text-sm text-muted-foreground">{cash.footnote}</div> : null}
      {cash.note ? <div className="text-sm text-muted-foreground">{cash.note}</div> : null}
    </Section>
  )
}
