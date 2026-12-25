// The company page: what answers whether one company is worth buying, block by block in the order of the design. Every
// visible value is a payload field; this file computes nothing.
import type { Sources } from '@/generated/company_page.v1'
import { page } from '@/shell/page'
import { validate, type Payload } from '@/types/company_page'
import { CashBlock } from './CashBlock'
import { HealthBlock } from './HealthBlock'
import { PositionBlock } from './PositionBlock'
import { PriceBlock } from './PriceBlock'
import { PutsBlock } from './PutsBlock'
import { QuartersBlock } from './QuartersBlock'
import { BlockLink } from './Section'
import { SummaryBlock } from './SummaryBlock'

function SourcesBlock({ sources }: { sources: Sources }) {
  return (
    <section data-block="sources" className="rounded-xl border border-border bg-card px-5 py-2">
      <details>
        <summary className="flex min-h-11 cursor-pointer items-center text-sm text-muted-foreground">{sources.title}</summary>
        <ul className="flex flex-col gap-1 pb-2 text-sm">
          {sources.lines.map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
        <BlockLink link={sources.link} />
      </details>
    </section>
  )
}

export function CompanyPage({ payload }: { payload: Payload }) {
  const { header, summary, health, price, cash, quarters, position, puts, sources } = payload
  return (
    <div className="mx-auto flex max-w-240 flex-col gap-4.5 pt-1 pb-10 tabular-nums">
      {header === null ? (
        <h1 className="text-2xl font-semibold">公司</h1>
      ) : (
        <header>
          <h1 className="text-[1.75rem] leading-9 font-bold">{header.title}</h1>
          <p className="text-[0.875rem] text-muted-foreground">{header.price_text}</p>
        </header>
      )}
      {payload.gaps.map((g) => (
        <p key={g.reason} data-gap={g.reason} className="rounded-lg border border-border bg-card p-3 text-sm">
          {g.text}
        </p>
      ))}
      {payload.choices.length > 0 ? (
        <ul data-choices className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
          {payload.choices.map((c) => (
            <li key={c.key}>
              <a href={c.path} className="inline-block py-2 text-primary hover:underline">
                {c.label}
              </a>
            </li>
          ))}
        </ul>
      ) : null}
      {summary === null ? null : <SummaryBlock summary={summary} />}
      {health === null ? null : <HealthBlock health={health} />}
      {price === null ? null : <PriceBlock price={price} />}
      {cash === null ? null : <CashBlock cash={cash} />}
      {quarters === null ? null : <QuartersBlock quarters={quarters} />}
      {position === null ? null : <PositionBlock position={position} />}
      {puts === null ? null : <PutsBlock puts={puts} />}
      {sources === null ? null : <SourcesBlock sources={sources} />}
    </div>
  )
}

export const registration = { schema: 'company_page', page: page<Payload>(validate, CompanyPage) }
