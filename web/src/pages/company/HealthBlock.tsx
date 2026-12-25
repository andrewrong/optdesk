// The health check: one row per aspect that opens to its items with their numbers.
import type { Aspect, Health, Item } from '@/generated/company_page.v1'
import { Section } from './Section'

const stateTones: Record<Item['state'], string> = {
  pass: 'text-success',
  fail: 'text-down',
  no_data: 'text-muted-foreground',
  not_applicable: 'text-muted-foreground',
}

function AspectRow({ aspect, open }: { aspect: Aspect; open: boolean }) {
  return (
    <details data-aspect={aspect.key} open={open} className="border-t border-border">
      <summary className="flex min-h-17 cursor-pointer flex-wrap content-center items-center gap-x-3.5 gap-y-1.5 py-3">
        <b className="w-18.5 text-[1rem]">{aspect.name}</b>
        <span className="flex w-36 gap-1">
          {aspect.segments.map((s, i) => (
            <span key={i} data-segment={s} className={`h-3 flex-1 rounded-sm ${s === 'pass' ? 'bg-success/70' : 'bg-down/60'}`} />
          ))}
        </span>
        <span className="w-16 text-sm text-muted-foreground">{aspect.count_text}</span>
        <span className="flex-1 basis-64 text-[0.9375rem] leading-normal">{aspect.summary}</span>
      </summary>
      <ul>
        {aspect.items.map((item) => (
          <li key={item.key} data-item={item.key} className="flex gap-3 py-2 text-[0.90625rem] leading-normal">
            <b className={`w-12 shrink-0 ${stateTones[item.state]}`}>{item.label}</b>
            <span>{item.text}</span>
          </li>
        ))}
      </ul>
    </details>
  )
}

export function HealthBlock({ health }: { health: Health }) {
  return (
    <Section name="health" title={health.title} sentence={health.sentence} reason={health.reason}>
      {health.aspects.length > 0 ? (
        <div>
          {health.aspects.map((a, i) => (
            <AspectRow key={a.key} aspect={a} open={i === 0} />
          ))}
        </div>
      ) : null}
      {health.footnote ? <div className="text-sm text-muted-foreground">{health.footnote}</div> : null}
    </Section>
  )
}
