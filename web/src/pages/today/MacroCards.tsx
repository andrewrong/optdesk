// The macro cards: the environment rows, the sector bars of one month and the weekly trend of the sectors.
import type { Environment, EnvironmentRow, Sectors, Trend } from '@/generated/today_page.v1'
import { Card, CardLink, Footnote, moveTones } from './Card'

const effects: Record<EnvironmentRow['effect'], string> = { help: 'text-success', hurt: 'text-down', flat: '' }

export function EnvironmentCard({ environment }: { environment: Environment }) {
  return (
    <Card name="environment" head={environment}>
      <ul>
        {environment.rows.map((r) => (
          <li key={r.key} data-environment={r.key} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 border-t border-border py-3">
            <span className="shrink-0 basis-[7.375rem] text-[0.9375rem]">{r.label}</span>
            <b className="shrink-0 basis-[4.375rem] text-[1.0625rem]">{r.value}</b>
            <span className={`shrink-0 basis-[9.375rem] text-[0.875rem] ${effects[r.effect]}`}>{r.change}</span>
            <span className="grow basis-[16.25rem] text-[0.90625rem] leading-[1.375rem] text-muted-foreground">{r.text}</span>
          </li>
        ))}
      </ul>
      <CardLink link={environment.link} />
    </Card>
  )
}

export function SectorsCard({ sectors }: { sectors: Sectors }) {
  return (
    <Card name="sectors" head={sectors}>
      <div className="flex flex-col gap-[0.5625rem]">
        {sectors.rows.map((r) => (
          <div key={r.name} className="flex items-center gap-2.5 text-[0.90625rem]">
            <span className="shrink-0 basis-[4.625rem]">{r.name}</span>
            <span className="relative h-[1.125rem] flex-1 bg-muted">
              <span
                className={`absolute top-0 h-[1.125rem] ${r.up ? 'left-1/2 bg-success/70' : 'right-1/2 bg-down/70'}`}
                style={{ width: `${r.width}%` }}
              />
            </span>
            <b className={`shrink-0 basis-[3.625rem] text-right ${r.up ? 'text-success' : 'text-down'}`}>{r.text}</b>
          </div>
        ))}
      </div>
      <Footnote text={sectors.footnote} />
    </Card>
  )
}

const bands: Record<string, string> = {
  strong_3_up: 'bg-success/80',
  strong_1_3: 'bg-success/40',
  flat: 'bg-muted',
  weak_1_3: 'bg-down/40',
  weak_3_up: 'bg-down/75',
}

export function TrendCard({ trend }: { trend: Trend }) {
  return (
    <Card name="trend" head={trend}>
      {trend.rows.length > 0 ? (
        <div data-trend className="flex flex-col gap-[0.4375rem]">
          <div className="flex flex-wrap gap-x-3 gap-y-1 text-[0.8125rem] text-muted-foreground">
            <span className="shrink-0 basis-[4.125rem]">每格一周</span>
            <span className="flex grow basis-[13.125rem] justify-between">
              {trend.heads.map((h) => (
                <span key={h}>{h}</span>
              ))}
            </span>
            <span className="shrink-0 basis-[9.375rem] text-right">近 4 周</span>
          </div>
          {trend.rows.map((r) => (
            <div key={r.name} className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span className="shrink-0 basis-[4.125rem] text-[0.90625rem]">{r.name}</span>
              <span className="flex grow basis-[13.125rem] gap-[0.1875rem]">
                {r.cells.map((c) => (
                  <span key={c.title} title={c.title} className={`h-[1.625rem] flex-1 rounded-sm ${bands[c.band] ?? 'bg-muted'}`} />
                ))}
              </span>
              <span className="flex shrink-0 basis-[9.375rem] justify-between text-[0.875rem]">
                <b className={moveTones[r.tone] || 'text-muted-foreground'}>{r.state}</b>
                <span>{r.near}</span>
              </span>
            </div>
          ))}
        </div>
      ) : null}
      <div className="flex flex-wrap gap-x-4 gap-y-1.5 text-[0.8125rem] text-muted-foreground">
        {trend.rows.length > 0
          ? trend.legend.map((l) => (
              <span key={l.band} className="inline-flex items-center gap-[0.3125rem]">
                <span className={`h-3 w-4 rounded-sm ${bands[l.band]}`} />
                {l.text}
              </span>
            ))
          : null}
      </div>
      <Footnote text={trend.footnote} />
      <CardLink link={trend.link} />
    </Card>
  )
}
