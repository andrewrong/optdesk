// The today page: the conclusion, then the macro picture, the companies, the account and the days ahead. Every
// figure and sentence is a payload field; this file computes nothing.
import type { Account, Coming, Data, Summary } from '@/generated/today_page.v1'
import { page } from '@/shell/page'
import { validate, type Payload } from '@/types/today_page'
import { Card, CardLink } from './Card'
import { ChangesCard, NearestCard } from './CompanyCards'
import { EnvironmentCard, SectorsCard, TrendCard } from './MacroCards'

function SummaryCard({ summary }: { summary: Summary }) {
  return (
    <section data-block="summary" className="flex flex-col gap-3.5 rounded-xl border border-border bg-card p-5">
      <p className="text-[1.25rem] leading-[1.9375rem] font-semibold">{summary.sentence}</p>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(13.125rem,1fr))] gap-3">
        {summary.cards.map((c) => (
          <div key={c.key} data-card={c.key} className="flex flex-col gap-0.5 rounded-[0.625rem] bg-muted p-3.5">
            <div className="text-[0.8125rem] text-muted-foreground">{c.label}</div>
            <div className={`text-[1.625rem] leading-[2.125rem] font-bold ${c.tone === 'warn' ? 'text-warn' : ''}`}>{c.value}</div>
            <div className="text-[0.8125rem] leading-[1.1875rem] text-muted-foreground">{c.note}</div>
          </div>
        ))}
      </div>
    </section>
  )
}

function AccountCard({ account }: { account: Account }) {
  return (
    <Card name="account" head={account}>
      <ul>
        {account.items.map((i, n) => (
          <li key={`${n} ${i.title}`}>
            <a href={account.link.path} className="flex flex-wrap gap-x-4 gap-y-1.5 border-t border-border py-3.5">
              <div className="shrink-0 basis-[5.5rem]">
                <span
                  className={`rounded-md px-[0.5625rem] py-[0.1875rem] text-[0.8125rem] font-semibold whitespace-nowrap ${i.tone === 'act' ? 'bg-down/10 text-down' : 'bg-warn/10 text-warn'}`}
                >
                  {i.tag}
                </span>
              </div>
              <div className="flex grow basis-[18.75rem] flex-col gap-[0.1875rem]">
                <b className="text-[1rem] leading-[1.4375rem]">{i.title}</b>
                <span className="text-[0.90625rem] leading-[1.375rem] text-muted-foreground">{i.detail}</span>
              </div>
              {i.action ? (
                <div data-action className="grow basis-[13.125rem] text-[0.90625rem] leading-[1.375rem] text-foreground">
                  {i.action}
                </div>
              ) : null}
            </a>
          </li>
        ))}
      </ul>
      <CardLink link={account.link} />
    </Card>
  )
}

function ComingCard({ coming }: { coming: Coming }) {
  return (
    <Card name="coming" head={coming}>
      <ul>
        {coming.rows.map((r) => (
          <li key={r.date + r.text} className="flex gap-4 border-t border-border py-[0.6875rem] text-[0.9375rem] leading-[1.375rem]">
            <b className="shrink-0 basis-[5.75rem]">{r.date}</b>
            <span className="flex-1">
              {r.text}
              <span className="text-muted-foreground">{r.note}</span>
            </span>
          </li>
        ))}
      </ul>
    </Card>
  )
}

function DataCard({ data }: { data: Data }) {
  return (
    <section data-block="data" className="rounded-xl border border-border bg-card px-5 py-5">
      <details>
        <summary className="flex min-h-11 cursor-pointer items-center text-[0.875rem] text-muted-foreground">{data.title}</summary>
        <p className="text-[0.90625rem] leading-[1.4375rem]">{data.lines.join('')}</p>
      </details>
    </section>
  )
}

function Group({ title }: { title: string }) {
  return <h2 className="mt-3.5 -mb-1 text-[0.9375rem] leading-[1.375rem] font-semibold text-muted-foreground">{title}</h2>
}

export function TodayPage({ payload }: { payload: Payload }) {
  const { summary, macro, company, account, coming, data } = payload
  return (
    <div className="mx-auto flex max-w-240 flex-col gap-4.5 pt-1 pb-10 tabular-nums">
      <header>
        <h1 className="text-[1.75rem] leading-9 font-bold">{payload.title}</h1>
        <p className="text-[0.875rem] text-muted-foreground">{payload.date_text}</p>
      </header>
      <SummaryCard summary={summary} />
      <Group title="宏观" />
      <EnvironmentCard environment={macro.environment} />
      <SectorsCard sectors={macro.sectors} />
      <TrendCard trend={macro.trend} />
      <Group title="公司" />
      <ChangesCard changes={company.changes} />
      <NearestCard nearest={company.nearest} />
      <Group title="我的账户" />
      <AccountCard account={account} />
      <Group title="接下来" />
      <ComingCard coming={coming} />
      <DataCard data={data} />
    </div>
  )
}

export const registration = { schema: 'today_page', page: page<Payload>(validate, TodayPage) }
