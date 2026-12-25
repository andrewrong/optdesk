// Is it expensive now: the price axis with the buy, fair and trim zones. Every position is a percentage of the payload.
import type { Chart, Price, Zone } from '@/generated/company_page.v1'
import { BlockLink, Section } from './Section'

const zoneTones: Record<Zone['key'], { band: string; text: string }> = {
  buy: { band: 'bg-success/50', text: 'text-success' },
  fair: { band: 'bg-primary/30', text: 'text-primary' },
  trim: { band: 'bg-down/30', text: 'text-down' },
}

function PriceAxis({ chart }: { chart: Chart }) {
  return (
    <div role="img" aria-label={chart.aria} className="relative h-32">
      <div className="absolute inset-x-0 top-11 h-8 bg-muted" />
      {chart.zones.map((z) => (
        <div key={z.key}>
          <div
            data-zone={z.key}
            className={`absolute top-11 h-8 ${zoneTones[z.key].band}`}
            style={{ left: `${z.left}%`, width: `calc(${z.right}% - ${z.left}%)` }}
          />
          <div
            className={`absolute top-20 -translate-x-1/2 text-center text-sm whitespace-nowrap ${zoneTones[z.key].text}`}
            style={{ left: `calc((${z.left}% + ${z.right}%) / 2)` }}
          >
            {z.label}
            <br />
            <span className="text-muted-foreground">{z.range}</span>
          </div>
        </div>
      ))}
      <div className="absolute top-11 h-8 w-0.5 bg-success" style={{ left: `${chart.heavy.left}%` }} />
      {/* the label hangs on its mark by the mark's own share of the width, so it stays inside the axis at both ends */}
      <div
        className="absolute top-5 text-sm whitespace-nowrap"
        style={{ left: `${chart.heavy.left}%`, transform: `translateX(-${chart.heavy.left}%)` }}
      >
        {chart.heavy.label}
      </div>
      <div className="absolute top-6 h-14 w-0.5 bg-foreground" style={{ left: `${chart.close.left}%` }} />
      <b
        className="absolute top-0 text-base whitespace-nowrap"
        style={{ left: `${chart.close.left}%`, transform: `translateX(-${chart.close.left}%)` }}
      >
        {chart.close.label}
      </b>
    </div>
  )
}

export function PriceBlock({ price }: { price: Price }) {
  return (
    <Section name="price" title={price.title} sentence={price.sentence} reason={price.reason}>
      {price.chart === null ? null : <PriceAxis chart={price.chart} />}
      {price.footnote ? <div className="text-sm text-muted-foreground">{price.footnote}</div> : null}
      <BlockLink link={price.link} />
    </Section>
  )
}
