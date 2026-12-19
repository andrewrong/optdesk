// One chart of the liquidity page, drawn from one window of the vm (ChartSet.windows[w]). Every number and text is
// the vm's; this file only lays the points out as rows for recharts: a category per day, a stack of floating bars
// for the waterfall. Labels sit on a card-coloured outline so they do not disappear into the lines.
import { useEffect, useState } from 'react'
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
  useChartWidth,
  usePlotArea,
  useXAxisScale,
  ZIndexLayer,
  DefaultZIndexes,
  useYAxisScale,
  XAxis,
  YAxis,
} from 'recharts'
import { ChartContainer, ChartTooltip, ChartTooltipContent } from '@/components/ui/chart'
import type { LiquidityPage } from '@/generated/liquidity_page.v1'
import { floorOf, fmt, niceStep, hiOf, hi2, labelBox, lo2, loOf, placeLabels, signed, spanDomain, barsTicks, type Box } from './chartLayout'
import { pts } from './points'

type ChartSet = LiquidityPage['questions'][number]['charts'][number]
export type Window = NonNullable<ChartSet['windows']['2y']>
type Series = Window['series'][number]
type Row = Record<string, string | number | number[]>

const COLORS = ['var(--chart-1)', 'var(--chart-3)', 'var(--chart-2)', 'var(--chart-4)']
export const colorOf = (index: number) => COLORS[index % COLORS.length]!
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
  const step = niceStep((hi - lo + 2 * pad) / 4)
  return [floorOf((lo - pad) / step) * step, -floorOf(-(hi + pad) / step) * step]
}

function clampEnds(rows: Row[], floor: number): Row[] {
  return rows.map((r) => (r.ends === 1 ? { ...r, range: [floor, Number(r.value)] } : r))
}

function Notes({ markers }: { markers: Window['markers'] }) {
  return (
    <ul className="mt-1 space-y-0.5 text-xs text-muted-foreground" data-chart-notes>
      {markers.map((m, i) => (
        <li key={`m${i}`}>{m.text}</li>
      ))}
    </ul>
  )
}

// Width of the chart the probe sits in, told to the parent: a narrow chart keeps only its latest marker's text.
const NARROW = 420
function WidthProbe({ onNarrow }: { onNarrow: (narrow: boolean) => void }) {
  const width = useChartWidth()
  useEffect(() => onNarrow((width ?? NARROW + 1) <= NARROW), [width, onNarrow])
  return null
}

// Marker texts, placed together so that no text covers another or a reference-line label (placeLabels).
function MarkerLayer({ w, narrow }: { w: Window; narrow: boolean }) {
  const area = usePlotArea()
  const xs = useXAxisScale()
  const ys = useYAxisScale()
  if (!area || !xs || !ys) return null
  const shown = narrow ? w.markers.filter((m) => m.kind === 'now') : w.markers
  const band = (xs as unknown as { bandwidth?: () => number }).bandwidth?.() ?? 0
  const items = shown.map((m) => ({ text: m.text, x: Number(xs(m.day)) + band / 2, y: Number(ys(m.value)) }))
  const taken: Box[] = w.ref_lines.map((r) =>
    labelBox(r.label, { x: area.x + 4, y: Number(ys(r.value)) + (r.value < 0 ? 13 : -4), anchor: 'start' }),
  )
  const spots = placeLabels(items, taken, { x: area.x, y: area.y, w: area.width, h: area.height })
  return (
    <ZIndexLayer zIndex={DefaultZIndexes.label}>
    <g data-marker-labels>
      {shown.map((m, i) => (
        <text key={i} x={spots[i]!.x} y={spots[i]!.y} textAnchor={spots[i]!.anchor} fill="var(--foreground)" {...OUTLINE}>
          {m.text}
        </text>
      ))}
    </g>
    </ZIndexLayer>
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
          zIndex={-90}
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
          />
          )
        })}
    </>
  )
}

function seriesNode(shape: ChartSet['shape'], s: Series, color: string, rows: Row[]) {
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

type PanelProps = {
  data: Row[]
  w: Window
  series: readonly Series[]
  shape: ChartSet['shape']
  colors: readonly string[]
  ticks?: number[]
  domain?: [number, number] | ((d: readonly [number, number]) => [number, number])
  height: string
  panel: string
  showX: boolean
  waterfall?: boolean
  narrow?: boolean
  onNarrow?: (narrow: boolean) => void
  unit?: string
}

function Panel(p: PanelProps) {
  const { data, w, series, shape, panel, waterfall } = p
  const margin = { top: p.panel === 'main' ? 28 : 6, right: 12, bottom: 0, left: 0 }
  const config = Object.fromEntries(series.map((s, i) => [s.key, { label: s.label, color: p.colors[i] }]))
  return (
    <div data-panel={panel}>
      <ChartContainer config={config} className={`${p.height} w-full justify-start`}>
        <ComposedChart data={data} margin={margin}>
          <CartesianGrid vertical={false} stroke="var(--border)" />
          <XAxis dataKey="day" hide={!p.showX} tickLine={false} interval="preserveStartEnd" minTickGap={48} />
          <YAxis
            tickLine={false}
            axisLine={false}
            width={56}
            unit={p.unit === '%' ? '%' : undefined}
            domain={p.domain}
            ticks={p.ticks}
            allowDataOverflow={waterfall}
            tickFormatter={(v: number) => fmt(v, waterfall ? 0 : 2)}
          />
          <ChartTooltip content={<ChartTooltipContent />} />
          {waterfall ? (
            <Bar dataKey="range" name={w.unit} className="series-waterfall" isAnimationActive={false}>
              <LabelList
                dataKey="value"
                content={(props: { x?: unknown; y?: unknown; width?: unknown; index?: number }) => {
                  const r = data[props.index ?? 0]
                  if (!r) return null
                  const text = r.ends === 1 ? fmt(Number(r.value), 2) : signed(Number(r.value))
                  return (
                    <text x={Number(props.x) + Number(props.width) / 2} y={Number(props.y) - 4} textAnchor="middle" fill="var(--foreground)" {...OUTLINE}>
                      {text}
                    </text>
                  )
                }}
              />
              {data.map((r, i) => (
                <Cell
                  key={String(r.key)}
                  className={`series-${String(r.key)}`}
                  fill={r.ends === 1 ? 'var(--muted-foreground)' : Number(r.value) >= 0 ? 'var(--success)' : 'var(--down)'}
                  data-step={i}
                />
              ))}
            </Bar>
          ) : (
            series.map((s, i) => seriesNode(shape, s, p.colors[i]!, data))
          )}
          {panel === 'main' && <Overlays w={w} marked={!waterfall} />}
          {panel === 'main' && !waterfall && <MarkerLayer w={w} narrow={p.narrow ?? false} />}
          {p.onNarrow && <WidthProbe onNarrow={p.onNarrow} />}
        </ComposedChart>
      </ChartContainer>
    </div>
  )
}

export function LiquidityChart({ shape, w }: { shape: ChartSet['shape']; w: Window }) {
  const [narrow, setNarrow] = useState(false)
  const waterfall = shape === 'waterfall'
  const steps = waterfall ? stepRows(w.series) : []
  const domain = waterfall ? stepDomain(steps) : undefined
  const data = waterfall && domain ? clampEnds(steps, domain[0]) : dayRows(w)
  // A series of another unit (srf) goes to a small chart under the main one, with its own axis and the same days.
  const srf = shape === 'line' ? w.series.filter((s) => s.key === 'srf') : []
  const main = w.series.filter((s) => !srf.includes(s))
  const colors = w.series.map((_, i) => colorOf(i))
  const colorFor = (list: readonly Series[]) => list.map((s) => colors[w.series.indexOf(s)]!)
  const mainVals = main.flatMap((s) => pts(s.points).map(([, v]) => Number(v)))
  const barTicks = shape === 'bars' && mainVals.length > 0 ? barsTicks(w, [loOf(mainVals), hiOf(mainVals)]) : undefined
  const notes = waterfall ? w.markers : narrow ? w.markers.filter((m) => m.kind !== 'now') : []
  return (
    <div data-chart-body>
      <Panel
        panel="main"
        data={data}
        w={w}
        series={main}
        shape={shape}
        colors={colorFor(main)}
        domain={domain ?? spanDomain(w, shape)}
        ticks={barTicks}
        height={srf.length > 0 ? 'h-40' : 'h-48'}
        showX={srf.length === 0}
        waterfall={waterfall}
        narrow={narrow}
        onNarrow={setNarrow}
        unit={w.unit}
      />
      {srf.length > 0 && (
        <Panel panel="srf" data={data} w={w} series={srf} shape={shape} colors={colorFor(srf)} height="h-20" showX unit="" />
      )}
      <Notes markers={notes} />
    </div>
  )
}
