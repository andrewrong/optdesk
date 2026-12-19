// The liquidity page (page.liquidity_page.v1): a first screen (state word, verdict, three evidence cards) and five
// question blocks, in the order of the design. Every word, point, band, marker and shaded day is the vm's; the only
// state here is which window of a chart is shown.
import { useState } from 'react'
import { page } from '@/shell/page'
import { validate, type Payload } from '@/types/liquidity_page'
import { colorOf, LiquidityChart, type Window } from './LiquidityChart'
import { fmt } from './chartLayout'
import { Spark } from './Spark'

type Question = Payload['questions'][number]
type Indicator = NonNullable<Payload['indicators']>[number]
type ChartSet = Question['charts'][number]
type WindowKey = keyof ChartSet['windows']

const BLOCK = 'rounded-lg border bg-card p-4 text-card-foreground'
const WINDOW_LABEL: Record<WindowKey, string> = { '1y': '1年', '2y': '2年', '5y': '5年', all: '全部' }
const WINDOW_ORDER: readonly WindowKey[] = ['1y', '2y', '5y', 'all']
const CARD_KIND = { quantity: '数量', price: '价格', spread: '扩散' } as const
const KIND_LABEL = { month_end: '月末', quarter_end: '季末', tax_day: '缴税日', event: '事件' } as const

// Red-green bars: the legend names the two colours, not the series.
const SIGNED_LEGEND = [
  { color: 'var(--success)', text: '绿：增加' },
  { color: 'var(--down)', text: '红：减少' },
] as const

function Hero({ hero }: { hero: Payload['hero'] }) {
  return (
    <section className={BLOCK} data-hero>
      <p>
        <span className="rounded-md border border-emerald-200 bg-emerald-50 px-2 py-0.5 text-sm font-medium text-emerald-800">
          资金面 · {hero.state}
        </span>
      </p>
      <h2 className="mt-3 text-xl font-semibold">{hero.headline}</h2>
      <div className="mt-4 grid gap-3 md:grid-cols-3">
        {hero.cards.map((card) => (
          <div key={card.title} className="rounded-lg bg-muted p-3" data-hero-card={card.kind}>
            <div className="text-xs text-muted-foreground">
              {CARD_KIND[card.kind]} · {card.title}
            </div>
            <div className="text-2xl font-semibold">{card.value}</div>
            {card.note !== undefined && <div className="text-xs text-muted-foreground">{card.note}</div>}
            {card.day !== null && <div className="text-xs text-muted-foreground">{card.day}</div>}
            <Spark points={card.spark} />
          </div>
        ))}
      </div>
      <p className="mt-4 border-t pt-3 text-xs text-muted-foreground">{hero.footer}</p>
    </section>
  )
}

function Chart({ chart }: { chart: ChartSet }) {
  const [chosen, setChosen] = useState<WindowKey>(chart.default_window)
  const keys = WINDOW_ORDER.filter((k) => chart.windows[k] !== undefined)
  const w = chart.windows[chosen] as Window
  const signed = chart.shape === 'waterfall' || chart.shape === 'bars'
  return (
    <div className="mt-3" data-chart={chart.id}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-medium">
          {chart.title} <span className="text-xs font-normal text-muted-foreground">{w.unit}</span>
        </h3>
        {keys.length > 1 && (
          <div className="flex gap-1" role="group" aria-label="时间窗口">
            {keys.map((k) => (
              <button
                key={k}
                type="button"
                data-window={k}
                aria-pressed={k === chosen}
                onClick={() => setChosen(k)}
                className="rounded-md border px-2 py-0.5 text-xs aria-pressed:bg-secondary aria-pressed:font-medium"
              >
                {WINDOW_LABEL[k]}
              </button>
            ))}
          </div>
        )}
      </div>
            <LiquidityChart shape={chart.shape} w={w} />
      {signed ? (
        <ul className="flex flex-wrap gap-x-4 text-xs text-muted-foreground" data-legend data-signed-legend>
          {SIGNED_LEGEND.map((l) => (
            <li key={l.color} className="flex items-center gap-1">
              <span data-legend-swatch className="inline-block h-2 w-2 rounded-sm" style={{ backgroundColor: l.color }} />
              {l.text}
            </li>
          ))}
        </ul>
      ) : (
        <ul className="flex flex-wrap gap-x-4 text-xs text-muted-foreground" data-legend>
          {w.series.map((s, i) => (
            <li key={s.key} data-series-key={s.key} className="flex items-center gap-1">
              <span
                data-legend-swatch
                className="inline-block h-2 w-2 rounded-sm"
                style={{ backgroundColor: colorOf(i) }}
              />
              {s.label}
            </li>
          ))}
        </ul>
      )}
      <p className="mt-2 text-sm">{w.summary}</p>
      <p className="mt-1 text-xs text-muted-foreground" data-evidence>
        数据：
        {w.evidence.map((e) => `${e.series} ${e.day} ${fmt(e.value, 2)}`).join('；')}
      </p>
    </div>
  )
}

function Calendar({ rows }: { rows: NonNullable<Question['calendar']> }) {
  return (
    <table className="mt-4 w-full text-sm" data-calendar>
      <thead>
        <tr className="border-b text-left text-xs text-muted-foreground">
          <th className="py-1 pr-3 font-normal">日期</th>
          <th className="py-1 font-normal">类别</th>
          <th className="py-1 font-normal">事件</th>
        </tr>
      </thead>
      <tbody>
        {rows.map((r, i) => (
          <tr key={i} className="border-b" data-calendar-row={r.kind}>
            <td className="py-1.5 pr-3">{r.day}</td>
            <td className="py-1.5">{KIND_LABEL[r.kind]}</td>
            <td className="py-1.5 font-medium">{r.text}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function QuestionBlock({ q, index }: { q: Question; index: number }) {
  return (
    <section className={BLOCK} data-question={q.id}>
      <div className="text-xs text-muted-foreground">问题 {index + 1}</div>
      <h2 className="text-lg font-semibold">{q.title}</h2>
      <p className="mt-1">{q.summary}</p>
      {q.charts.map((c) => (
        <Chart key={c.id} chart={c} />
      ))}
      {q.calendar && <Calendar rows={q.calendar} />}
    </section>
  )
}

function Indicators({ rows }: { rows: readonly Indicator[] }) {
  return (
    <details className={BLOCK} data-indicators>
      <summary className="cursor-pointer text-sm font-semibold">全部指标 · 查具体数时再打开</summary>
      <ul className="mt-3 divide-y">
        {rows.map((r) => (
          <li key={r.code} className="flex flex-col gap-1 py-2 sm:flex-row sm:items-center sm:justify-between" data-indicator-row={r.code}>
            <div className="min-w-0">
              <div className="text-sm font-medium">{r.name}</div>
              <div className="text-xs text-muted-foreground">{r.code}</div>
            </div>
            <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-1">
              <div className="text-sm">
                <span className="font-semibold">{r.value}</span>
                {r.day !== null && <span className="ml-2 text-xs text-muted-foreground">{r.day}</span>}
                {r.change !== undefined && <span className="ml-2 text-xs text-muted-foreground">{r.change}</span>}
              </div>
              <div className="max-w-full overflow-hidden">
                <Spark points={r.spark} />
              </div>
            </div>
          </li>
        ))}
      </ul>
      <p className="mt-3 text-xs text-muted-foreground">NFCI、STLFSI4 每周会被发布方重估，只供查看。</p>
    </details>
  )
}

export function LiquidityPage({ payload }: { payload: Payload }) {
  return (
    <div className="mx-auto min-w-0 max-w-6xl space-y-4" data-page="liquidity-page">
      <header>
        <div className="text-xs text-muted-foreground">optdesk · 市场</div>
        <h1 className="text-2xl font-semibold">{payload.title}</h1>
      </header>
      <Hero hero={payload.hero} />
      {payload.questions.map((q, i) => (
        <QuestionBlock key={q.id} q={q} index={i} />
      ))}
      {payload.indicators !== undefined && <Indicators rows={payload.indicators} />}
    </div>
  )
}

export const registration = {
  schema: 'liquidity_page',
  page: page<Payload>(validate, LiquidityPage),
}
