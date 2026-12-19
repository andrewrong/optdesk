// One chart of the liquidity page, drawn from one window of the vm (ChartSet.windows[w]). Every number and text is
// the vm's; this file only lays the points out as rows for recharts: a category per day, a stack of floating bars
// for the waterfall. Labels sit on a card-coloured outline so they do not disappear into the lines.
import {
  Area,
  Bar,
  CartesianGrid,
  Cell,
  ComposedChart,
  Line,
  LabelList,
  ReferenceArea,
  ReferenceDot,
  ReferenceLine,
  usePlotArea,
  XAxis,
  YAxis,
} from 'recharts'
import { ChartContainer, ChartTooltip, ChartTooltipContent } from '@/components/ui/chart'
import type { LiquidityPage } from '@/generated/liquidity_page.v1'
import { pts } from './points'

type ChartSet = LiquidityPage['questions'][number]['charts'][number]
export type Window = NonNullable<ChartSet['windows']['2y']>
type Series = Window['series'][number]
type Row = Record<string, string | number | number[]>

const COLORS = ['var(--chart-1)', 'var(--chart-3)', 'var(--chart-2)', 'var(--chart-4)']
const colorOf = (index: number) => COLORS[index % COLORS.length]!
const OUTLINE = { stroke: 'var(--card)', strokeWidth: 3, paintOrder: 'stroke', fontSize: 11 } as const

// One row per day that any series, marker or shaded day names, in day order.
function dayRows(w: Window): Row[] {
  const rows = new Map<string, Row>()
  const row = (day: string) => {
    const found = rows.get(day) ?? { day }
    rows.set(day, found)
    return found
  }
  for (const s of w.series) for (const [day, value] of pts(s.points)) row(day)[s.key] = value
  for (const m of w.markers) row(m.day)
  for (const d of w.shade_days) row(d.day)
  return [...rows.values()].sort((a, b) => (String(a.day) < String(b.day) ? -1 : 1))
}

// The waterfall: the first and last step stand on zero, each step between floats from the running level.
function stepRows(series: readonly Series[]): Row[] {
  let level = 0
  const rows = series.map((s, i) => {
    const value = pts(s.points)[0]?.[1] ?? 0
    const ends = i === 0 || i === series.length - 1
    const from = ends ? 0 : level
    const to = ends ? value : level + value
    level = ends ? value : to
    return { day: s.label, key: s.key, value, range: [lo2(from, to), hi2(from, to)], ends: ends ? 1 : 0 }
  })
  return rows
}

// Axis window of the waterfall: tight around the running levels so the small steps are visible; the end bars stand on
// its floor instead of on zero.
function stepDomain(rows: Row[]): [number, number] {
  const levels = rows.flatMap((r) => (r.ends === 1 ? [Number(r.value)] : (r.range as number[])))
  const lo = loOf(levels)
  const hi = hiOf(levels)
  const pad = (hi - lo) * 0.08 || 1
  return [lo - pad, hi + pad]
}

// Axis window of a day chart: the data's own range widened to hold every marker, reference line and band, with room
// above and below so a marker's point and its text both stay inside the plot area.
function spanDomain(w: Window, shape: ChartSet['shape']) {
  const extra = [...w.markers.map((m) => m.value), ...w.ref_lines.map((r) => r.value), ...w.bands.flatMap((b) => [b.from, b.to])]
  return ([dMin, dMax]: readonly [number, number]): [number, number] => {
    const lo = loOf([dMin, shape === 'bars' ? 0 : dMin, ...extra])
    const hi = hiOf([dMax, shape === 'bars' ? 0 : dMax, ...extra])
    const pad = (hi - lo) * 0.14 || 1
    const step = niceStep((hi - lo + 2 * pad) / 4)
    return [floorOf((lo - pad) / step) * step, -floorOf(-(hi + pad) / step) * step]
  }
}

// A round tick step (1, 2 or 5 times a power of ten) near the wanted one.
function niceStep(raw: number): number {
  if (!(raw > 0)) return 1
  let base = 1
  while (raw / base >= 10) base *= 10
  while (raw / base < 1) base /= 10
  const m = raw / base
  return (m <= 1 ? 1 : m <= 2 ? 2 : m <= 5 ? 5 : 10) * base
}

function clampEnds(rows: Row[], floor: number): Row[] {
  return rows.map((r) => (r.ends === 1 ? { ...r, range: [floor, Number(r.value)] } : r))
}

// Plain comparisons and string work: the no-compute rule keeps Math and locale formatting out of src.
const lo2 = (a: number, b: number) => (a < b ? a : b)
const hi2 = (a: number, b: number) => (a > b ? a : b)
const loOf = (xs: readonly number[]) => xs.reduce(lo2)
const hiOf = (xs: readonly number[]) => xs.reduce(hi2)
const floorOf = (v: number) => (v % 1 === 0 || v > 0 ? v - (v % 1) : v - (v % 1) - 1)
const clamp = (v: number, a: number, b: number) => hi2(a, lo2(v, b))

// Thousands separators and at most `digits` decimals, from the number's own text.
function fmt(v: number, digits: number): string {
  const scale = 10 ** digits
  const neg = v < 0
  const whole = String(floorOf((neg ? -v : v) * scale + 0.5)).padStart(digits + 1, '0')
  const int = whole.slice(0, whole.length - digits)
  const frac = whole.slice(whole.length - digits).replace(/0+$/, '')
  const grouped = int.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  return `${neg && (+int > 0 || frac) ? '-' : ''}${grouped}${frac ? '.' + frac : ''}`
}

const signed = (v: number) => `${v > 0 ? '+' : v < 0 ? '−' : ''}${fmt(v < 0 ? -v : v, 2)}`

function Notes({ w, withMarkers }: { w: Window; withMarkers: boolean }) {
  return (
    <ul className="mt-1 space-y-0.5 text-xs text-muted-foreground" data-chart-notes>
      {withMarkers && w.markers.map((m, i) => <li key={`m${i}`}>{m.text}</li>)}
    </ul>
  )
}

// Marker text stays inside the plot area: above its point unless that would leave the top edge, then below; the text is
// kept clear of the left and right edges. Reference-line labels sit on the left, so the right end (where the latest
// marker usually is) is free for marker text.
function MarkerLabel(props: { viewBox?: unknown; value?: unknown }) {
  const area = usePlotArea()
  const box = (props.viewBox ?? {}) as { x?: number; y?: number }
  const x = box.x ?? 0
  const y = box.y ?? 0
  const text = String(props.value ?? '')
  if (!area) return null
  const half = (text.length * 11) / 2
  const cx = clamp(x, area.x + half + 2, area.x + area.width - half - 2)
  const above = y - 10 >= area.y + 10 && y <= area.y + area.height * 0.7
  const ty = clamp(above ? y - 10 : y + 18, area.y + 10, area.y + area.height - 8)
  return (
    <text x={cx} y={ty} textAnchor="middle" fill="var(--foreground)" {...OUTLINE}>
      {text}
    </text>
  )
}

// Reference-line label at the left end: above a line at or over the zero line, below a line under it, so a pair of
// lines symmetric about zero keeps its two labels apart.
function RefLabel(props: { viewBox?: unknown; value?: unknown; below?: boolean }) {
  const box = (props.viewBox ?? {}) as { x?: number; y?: number }
  const y = (box.y ?? 0) + (props.below ? 13 : -4)
  return (
    <text x={(box.x ?? 0) + 4} y={y} textAnchor="start" fill="var(--muted-foreground)" {...OUTLINE}>
      {String(props.value ?? '')}
    </text>
  )
}

function Overlays({ w, marked }: { w: Window; marked: boolean }) {
  return (
    <>
      {w.bands.map((b, i) => (
        <ReferenceArea
          key={`b${i}`}
          y1={b.from}
          y2={b.to}
          fill="var(--muted)"
          fillOpacity={0.6}
          ifOverflow="visible"
          label={{ value: b.label, position: 'insideTopLeft', fill: 'var(--muted-foreground)', ...OUTLINE }}
        />
      ))}
      {w.ref_lines.map((r, i) => (
        <ReferenceLine
          key={`r${i}`}
          y={r.value}
          stroke="var(--muted-foreground)"
          strokeDasharray="4 3"
          ifOverflow="visible"
          label={{ value: r.label, content: (p: object) => <RefLabel {...p} below={r.value < 0} /> }}
        />
      ))}
      {w.shade_days.map((d, i) => (
        <ReferenceLine
          key={`s${i}`}
          x={d.day}
          stroke="var(--muted)"
          strokeWidth={6}
          className="shade-day"
          data-shade-day={d.kind}
          ifOverflow="visible"
        />
      ))}
      {marked &&
        w.markers.map((m, i) => {
          return (
          <ReferenceDot
            key={`d${i}`}
            x={m.day}
            y={m.value}
            r={4}
            fill="var(--card)"
            stroke="var(--foreground)"
            strokeWidth={1.5}
            ifOverflow="visible"
            label={{ value: m.text, content: MarkerLabel }}
          />
          )
        })}
    </>
  )
}

function seriesNode(shape: ChartSet['shape'], s: Series, index: number, rows: Row[]) {
  const color = colorOf(index)
  const className = `series-${s.key}`
  const common = { key: s.key, dataKey: s.key, name: s.label, className, isAnimationActive: false }
  if (shape === 'stack_area') {
    return <Area {...common} stackId="a" type="monotone" stroke={color} fill={color} fillOpacity={0.35} dot={false} />
  }
  if (shape === 'bars' || s.key === 'srf') {
    return (
      <Bar {...common} fill={color}>
        {shape === 'bars' && rows.map((r) => <Cell key={String(r.day)} fill={Number(r[s.key]) < 0 ? 'var(--down)' : 'var(--success)'} />)}
      </Bar>
    )
  }
  return <Line {...common} type="monotone" stroke={color} strokeWidth={1.5} dot={false} />
}

export function LiquidityChart({ shape, w }: { shape: ChartSet['shape']; w: Window }) {
  const waterfall = shape === 'waterfall'
  const steps = waterfall ? stepRows(w.series) : []
  const domain: [number, number] | undefined = waterfall ? stepDomain(steps) : undefined
  const data = waterfall && domain ? clampEnds(steps, domain[0]) : dayRows(w)
  const margin = { top: 28, right: 12, bottom: 0, left: 0 }
  const config = Object.fromEntries(w.series.map((s, i) => [s.key, { label: s.label, color: colorOf(i) }]))
  return (
    <div data-chart-body>
      <ChartContainer config={config} className="h-48 w-full justify-start">
        <ComposedChart data={data} margin={margin}>
          <CartesianGrid vertical={false} stroke="var(--border)" />
          <XAxis dataKey="day" tickLine={false} interval="preserveStartEnd" minTickGap={48} />
          <YAxis
            tickLine={false}
            axisLine={false}
            width={56}
            unit={w.unit === '%' ? '%' : undefined}
            domain={domain ?? spanDomain(w, shape)}
            allowDataOverflow={waterfall}
            tickFormatter={(v: number) => fmt(v, waterfall ? 0 : 2)}
          />
          <ChartTooltip content={<ChartTooltipContent />} />
          {waterfall ? (
            <Bar dataKey="range" name={w.unit} className="series-waterfall" isAnimationActive={false}>
              <LabelList
                dataKey="value"
                content={(props: { x?: unknown; y?: unknown; width?: unknown; index?: number }) => {
                  const r = (data as Row[])[props.index ?? 0]
                  if (!r) return null
                  const text = r.ends === 1 ? fmt(Number(r.value), 2) : signed(Number(r.value))
                  return (
                    <text x={Number(props.x) + Number(props.width) / 2} y={Number(props.y) - 4} textAnchor="middle" fill="var(--foreground)" {...OUTLINE}>
                      {text}
                    </text>
                  )
                }}
              />
              {(data as Row[]).map((r, i) => (
                <Cell
                  key={String(r.key)}
                  className={`series-${String(r.key)}`}
                  fill={r.ends === 1 ? 'var(--muted-foreground)' : Number(r.value) >= 0 ? 'var(--success)' : 'var(--down)'}
                  data-step={i}
                />
              ))}
            </Bar>
          ) : (
            w.series.map((s, i) => seriesNode(shape, s, i, data))
          )}
          <Overlays w={w} marked={!waterfall} />
        </ComposedChart>
      </ChartContainer>
      <Notes w={w} withMarkers={waterfall} />
    </div>
  )
}
