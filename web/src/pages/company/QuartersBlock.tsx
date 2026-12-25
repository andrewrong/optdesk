// Is the company earning more or less: revenue and net income of the latest quarters, the newest in the darker colour.
import type { Bar, Quarters } from '@/generated/company_page.v1'
import { BlockLink, Section } from './Section'

// The tallest bar takes 85% of the column; the rest is the room of its figure.
function Column({ text, height, tone }: { text: string; height: string; tone: string }) {
  return (
    <div className="flex h-48 min-w-0 flex-1 flex-col items-center justify-end gap-0.5">
      <span className="text-xs whitespace-nowrap sm:text-sm">{text}</span>
      <span className={`block w-full shrink-0 ${tone}`} style={{ height: `calc(${height}% * 0.85)` }} />
    </div>
  )
}

function Quarter({ bar }: { bar: Bar }) {
  return (
    <div data-quarter={bar.label} className="flex min-w-0 flex-col gap-2">
      <div className="flex items-end gap-0.5">
        <Column text={bar.revenue_text} height={bar.revenue_height} tone={bar.latest ? 'bg-primary' : 'bg-primary/35'} />
        <Column text={bar.income_text} height={bar.income_height} tone={bar.latest ? 'bg-success' : 'bg-success/35'} />
      </div>
      <div className="text-center text-sm text-muted-foreground">{bar.label}</div>
    </div>
  )
}

export function QuartersBlock({ quarters }: { quarters: Quarters }) {
  return (
    <Section name="quarters" title={quarters.title} sentence={quarters.sentence} reason={quarters.reason}>
      {quarters.bars.length > 0 ? (
        <div className="grid grid-cols-6 items-end gap-2 sm:gap-6">
          {quarters.bars.map((b) => (
            <Quarter key={b.label} bar={b} />
          ))}
        </div>
      ) : null}
      {quarters.footnote ? <div className="text-sm text-muted-foreground">{quarters.footnote}</div> : null}
      <BlockLink link={quarters.link} />
    </Section>
  )
}
