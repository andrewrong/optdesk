// The company cards: the companies that changed and the ones nearest their buy zone.
import type { Changes, Nearest } from '@/generated/today_page.v1'
import { Card, CardLink, Footnote, moveTones } from './Card'

export function ChangesCard({ changes }: { changes: Changes }) {
  return (
    <Card name="changes" head={changes}>
      <ul>
        {changes.rows.map((r) => (
          <li key={r.key}>
            <a href={r.path} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 border-t border-border py-[0.8125rem]">
              <b className="shrink-0 basis-[7.375rem] text-[1rem]">{r.name}</b>
              <b className={`shrink-0 basis-[4.375rem] text-[0.9375rem] ${moveTones[r.tone]}`}>{r.move}</b>
              <span className="grow basis-[14.375rem] text-[0.9375rem] leading-[1.375rem]">{r.what}</span>
              <span className="grow basis-[14.375rem] text-[0.90625rem] leading-[1.375rem] text-muted-foreground">{r.note}</span>
            </a>
          </li>
        ))}
      </ul>
      <Footnote text={changes.footnote} />
    </Card>
  )
}

export function NearestCard({ nearest }: { nearest: Nearest }) {
  return (
    <Card name="nearest" head={nearest}>
      <div className="flex flex-col gap-[0.8125rem]">
        {nearest.rows.map((r) => (
          <div key={r.key} data-near={r.key} className="flex flex-col gap-[0.3125rem]">
            <div className="flex justify-between gap-2.5 text-[0.90625rem]">
              <span>
                <b>{r.name}</b> <span className="text-muted-foreground max-sm:text-[0.8125rem]">{r.price}</span>
              </span>
              <b className="shrink-0 whitespace-nowrap">{r.distance}</b>
            </div>
            <div className="h-3 rounded bg-muted">
              <div data-bar className="h-3 rounded bg-primary/50" style={{ width: `${r.width}%` }} />
            </div>
          </div>
        ))}
      </div>
      <Footnote text={nearest.footnote} />
      <CardLink link={nearest.link} />
    </Card>
  )
}
