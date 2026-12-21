// One chart of the liquidity page, drawn from one window of the vm (ChartSet.windows[w]). Every number and text is
// the vm's; this file only lays the points out as rows for recharts: a category per day, a stack of floating bars
// for the waterfall. Labels sit on a card-coloured outline so they do not disappear into the lines.
import { useCallback, useEffect, useState, type Dispatch, type SetStateAction } from 'react'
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
import { floorOf, fmt, niceStep, hiOf, hi2, lo2, loOf, placeLabels, lineBoxes, bandSpots, labelBox, zeroAxis, signed, spanDomain, barsTicks, type Box, type LabelOut } from './chartLayout'
import { pts } from './points'

type ChartSet = LiquidityPage['questions'][number]['charts'][number]
export type Window = NonNullable<ChartSet['windows']['2y']>
type Series = Window['series'][number]
type Row = Record<string, string | number | number[]>

const COLORS = ['var(--chart-1)', 'var(--chart-3)', 'var(--chart-2)', 'var(--chart-4)']
// Two series pairs are always the same two colours, a blue and an orange that stay apart in both themes and are not grey:
// reserves and the high-yield spread are blue, the overnight reverse repo and the Baa spread are orange.
const KEYED = {
  reserves: 'var(--chart-1)',
  hy: 'var(--chart-1)',
  rrp: 'var(--chart-warm)',
  baa10y: 'var(--chart-warm)',
} as const
export const colorOf = (index: number, key?: string) =>
  (key !== undefined && key in KEYED ? KEYED[key as keyof typeof KEYED] : undefined) ?? COLORS[index % COLORS.length]!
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
  for (const g of w.gaps ?? []) {
    row(g.from)
    row(g.to)
  }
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
    return { day: s.label, key: s.key, value, range: [lo2(from, to), hi2(from, to)], ends: ends ? 1 : 0, before: from, after: to, note: s.note ?? '' }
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

// The waterfall at a narrow width: every step under the chart, its name and its change.
function StepList({ rows }: { rows: Row[] }) {
  return (
    <ul className="mt-1 space-y-0.5 text-xs text-muted-foreground" data-step-list>
      {rows.map((r) => (
        <li key={String(r.key)}>
          {String(r.day)} {r.ends === 1 ? fmt(Number(r.value), 2) : signed(Number(r.value))}
        </li>
      ))}
    </ul>
  )
}

function Notes({ texts }: { texts: readonly string[] }) {
  return (
    <ul className="mt-1 space-y-0.5 text-xs text-muted-foreground" data-chart-notes>
      {texts.map((t, i) => (
        <li key={`m${i}`}>{t}</li>
      ))}
    </ul>
  )
}

// The texts of the reference lines and bands, under the chart: the chart itself keeps only the lines and the grey.
function RefNotes({ texts }: { texts: readonly string[] }) {
  if (texts.length === 0) return null
  return (
    <ul className="mt-1 space-y-0.5 text-xs text-muted-foreground" data-ref-notes>
      {texts.map((t, i) => (
        <li key={`r${i}`}>{t}</li>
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

// Boxes the series take on the plot, in pixels: lines (a stacked area: its layer tops) as small boxes along them, bars
// as the column from zero to the value.
function dataBoxes(w: Window, shape: ChartSet['shape'], xAt: (day: string) => number, yAt: (v: number) => number, band: number): Box[] {
  const series = w.series.filter((s) => s.key !== 'srf')
  if (shape === 'bars') {
    return series.flatMap((s) =>
      pts(s.points).map(([day, v]) => ({ x: xAt(day) - band / 2, y: lo2(yAt(v), yAt(0)), w: band, h: hi2(yAt(v), yAt(0)) - lo2(yAt(v), yAt(0)) })),
    )
  }
  const sum = new Map<string, number>()
  return series.flatMap((s) =>
    lineBoxes(
      pts(s.points).map(([day, v]) => {
        const top = shape === 'stack_area' ? (sum.get(day) ?? 0) + v : v
        if (shape === 'stack_area') sum.set(day, top)
        return { x: xAt(day), y: yAt(top) }
      }),
    ),
  )
}

// Marker texts, placed together so that no text covers another, a reference-line label or a series (placeLabels). A text
// with no free place near its dot is not drawn: it is reported to the parent, which lists it under the chart.
function MarkerLayer(props: { w: Window; narrow: boolean; shape: ChartSet['shape']; onUnplaced: (texts: string[]) => void }) {
  const { w, narrow, shape, onUnplaced } = props
  const area = usePlotArea()
  const xs = useXAxisScale()
  const ys = useYAxisScale()
  const shown = narrow ? w.markers.filter((m) => m.kind === 'now') : w.markers
  const band = (xs as unknown as { bandwidth?: () => number } | undefined)?.bandwidth?.() ?? 0
  let spots: (LabelOut | null)[] = []
  if (area && xs && ys) {
    const xAt = (day: string) => Number(xs(day)) + band / 2
    const yAt = (v: number) => Number(ys(v))
    const items = shown.map((m) => ({ text: m.text, x: xAt(m.day), y: yAt(m.value) }))
    const areaBox = { x: area.x, y: area.y, w: area.width, h: area.height }
    const bandBoxes = bandSpots(w.bands, yAt, areaBox, narrow).flatMap((s, i) => (s ? [labelBox(w.bands[i]!.label, s)] : []))
    const taken: Box[] = [...dataBoxes(w, shape, xAt, yAt, band), ...bandBoxes]
    spots = placeLabels(items, taken, { x: area.x, y: area.y, w: area.width, h: area.height })
  }
  const unplaced = shown.filter((_, i) => area && xs && ys && !spots[i]).map((m) => m.text)
  const key = unplaced.join('\n')
  useEffect(() => onUnplaced(key === '' ? [] : key.split('\n')), [key, onUnplaced])
  if (!area || !xs || !ys) return null
  return (
    <ZIndexLayer zIndex={DefaultZIndexes.label}>
    <g data-marker-labels>
      {shown.map((m, i) => {
        const spot = spots[i]
        return spot ? (
          <text key={i} x={spot.x} y={spot.y} textAnchor={spot.anchor} fill="var(--foreground)" {...OUTLINE}>
            {m.text}
          </text>
        ) : null
      })}
    </g>
    </ZIndexLayer>
  )
}

// The texts of the reference ranges, each inside its own range; a range too low for a line of text is reported to the
// parent, which lists its text under the chart.
function BandLayer(props: { w: Window; narrow: boolean; onUnplaced: (texts: string[]) => void }) {
  const { w, narrow, onUnplaced } = props
  const area = usePlotArea()
  const ys = useYAxisScale()
  const spots = area && ys ? bandSpots(w.bands, (v) => Number(ys(v)), { x: area.x, y: area.y, w: area.width, h: area.height }, narrow) : []
  const unplaced = w.bands.filter((b, i) => b.kind !== undefined && !spots[i]).map((b) => b.label)
  const key = unplaced.join('\n')
  useEffect(() => onUnplaced(key === '' ? [] : key.split('\n')), [key, onUnplaced])
  if (!area || !ys) return null
  return (
    <g data-band-labels>
      {w.bands.map((b, i) => {
        const spot = spots[i]
        return spot ? (
          <text key={i} data-band-label x={spot.x} y={spot.y} textAnchor={spot.anchor} {...LABEL}>
            {b.label}
          </text>
        ) : null
      })}
    </g>
  )
}

// A grey bar is as wide as one day of the chart, at least 1 and at most 6 pixels.
const SHADE_MIN = 1
const SHADE_MAX = 6
function shadeWidth(day: number): number {
  if (!(day > SHADE_MIN)) return SHADE_MIN
  return day < SHADE_MAX ? day : SHADE_MAX
}

// Fill of each reference range, by kind: five different colours of the page theme, light enough to read the lines on.
const BAND_FILL = {
  scarce: ['var(--down)', 0.22],
  tight: ['var(--warn)', 0.2],
  ample: ['var(--success)', 0.16],
  transition: ['var(--chart-1)', 0.12],
  abundant: ['var(--muted-foreground)', 0.1],
} as const
const LABEL = { fontSize: 11, fill: 'var(--foreground)' } as const

function Overlays({ w, marked, count }: { w: Window; marked: boolean; count: number }) {
  const area = usePlotArea()
  const day = area && count > 0 ? area.width / count : SHADE_MAX
  return (
    <>
      {w.bands.map((b, i) => {
        const [fill, opacity] = b.kind ? BAND_FILL[b.kind] : (['var(--muted)', 0.6] as const)
        return (
          <ReferenceArea
            key={`b${i}`}
            y1={b.from}
            y2={b.to}
            fill={fill}
            fillOpacity={opacity}
            ifOverflow="visible"
          />
        )
      })}
      {(w.gaps ?? []).map((g, i) => (
        <ReferenceArea
          key={`g${i}`}
          x1={g.from}
          x2={g.to}
          fill="var(--muted)"
          fillOpacity={0.9}
          ifOverflow="visible"
          data-gap
          label={{ value: g.label, position: 'insideTop', ...LABEL }}
        />
      ))}
      {w.ref_lines.map((r, i) => (
        <ReferenceLine
          key={`r${i}`}
          y={r.value}
          stroke="var(--muted-foreground)"
          strokeDasharray="4 3"
          ifOverflow="visible"
        />
      ))}
      {w.shade_days.map((d, i) => (
        <ReferenceLine
          key={`s${i}`}
          x={d.day}
          stroke="var(--muted)"
          strokeWidth={shadeWidth(day)}
          className="shade-day"
          data-shade-day={d.kind}
          zIndex={-90}
          ifOverflow="visible"
        />
      ))}
      {marked &&
        w.markers.map((m, i) => (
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
        ))}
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
  return <Line {...common} type="monotone" stroke={color} strokeWidth={1.5} dot={false} connectNulls />
}

const noop = () => {}

// The tooltip of a waterfall bar: the name, the change as a signed whole number, the reserves before and after, and
// the term's note. The two ends show the name and the whole-number balance. No decimals.
function WaterfallTip({ active, payload }: { active?: boolean; payload?: readonly { payload?: Row }[] }) {
  const r = payload?.[0]?.payload
  if (!active || !r) return null
  const ends = r.ends === 1
  return (
    <div data-waterfall-tip className="max-w-64 rounded-md border bg-popover p-2 text-xs text-popover-foreground shadow-md">
      <div className="font-medium">{String(r.day)}</div>
      {ends ? (
        <div>{fmt(Number(r.value), 0)} 亿美元</div>
      ) : (
        <>
          <div className="font-medium">{signed(Number(r.value), 0)} 亿美元</div>
          <div>
            准备金从 {fmt(Number(r.before), 0)} 变到 {fmt(Number(r.after), 0)}
          </div>
          {r.note !== '' && <div className="mt-1 text-muted-foreground">{String(r.note)}</div>}
        </>
      )}
    </div>
  )
}

// Under the waterfall, what each term means; open by default so it reads the same on a phone.
function TermHelp({ series }: { series: readonly Series[] }) {
  const terms = series.filter((s) => s.note)
  if (terms.length === 0) return null
  return (
    <details open data-term-help className="mt-2 text-xs">
      <summary className="cursor-pointer font-medium">每一项是什么意思</summary>
      <dl className="mt-1 space-y-1 text-muted-foreground">
        {terms.map((s) => (
          <div key={s.key} data-term>
            <dt className="inline font-medium text-foreground">{s.label}</dt>
            <dd className="ml-2 inline">{s.note}</dd>
          </div>
        ))}
      </dl>
    </details>
  )
}

type Unplaced = Record<string, string[]>
// Reports the marker texts one panel could not place; the state only changes when the texts do.
function useReport(set: Dispatch<SetStateAction<Unplaced>>, key: string) {
  return useCallback(
    (texts: string[]) => set((p) => ((p[key] ?? []).join('\n') === texts.join('\n') ? p : { ...p, [key]: texts })),
    [set, key],
  )
}

// Series drawn in a small chart under the main one: another unit or another size, with an own axis and the same days.
const SIDE_KEYS = ['srf', 'rrp'] as const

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
  onUnplaced?: (texts: string[]) => void
  onBands?: (texts: string[]) => void
  unit?: string
  days: number
}

function Panel(p: PanelProps) {
  const { data, w, series, shape, panel, waterfall } = p
  const margin = { top: p.panel === 'main' ? 28 : 6, right: 12, bottom: 0, left: 0 }
  const config = Object.fromEntries(series.map((s, i) => [s.key, { label: s.label, color: p.colors[i] }]))
  return (
    <div data-panel={panel}>
      {panel !== 'main' && (
        <div className="text-xs text-muted-foreground" data-panel-title>
          {series.map((s) => s.label).join('、')}
        </div>
      )}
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
          <ChartTooltip content={waterfall ? <WaterfallTip /> : <ChartTooltipContent />} />
          {waterfall ? (
            <Bar dataKey="range" name={w.unit} className="series-waterfall" isAnimationActive={false}>
              {!p.narrow && <LabelList
                dataKey="value"
                content={(props: { x?: unknown; y?: unknown; width?: unknown; index?: number }) => {
                  const r = data[props.index ?? 0]
                  if (!r) return null
                  const text = r.ends === 1 ? fmt(Number(r.value), 0) : signed(Number(r.value), 0)
                  return (
                    <text data-step-value x={Number(props.x) + Number(props.width) / 2} y={Number(props.y) - 4} textAnchor="middle" fill="var(--foreground)" {...OUTLINE}>
                      {text}
                    </text>
                  )
                }}
              />}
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
          <Overlays w={w} marked={!waterfall} count={p.days} />
          {!waterfall && <MarkerLayer w={w} narrow={p.narrow ?? false} shape={shape} onUnplaced={p.onUnplaced ?? noop} />}
          {!waterfall && p.onBands && <BandLayer w={w} narrow={p.narrow ?? false} onUnplaced={p.onBands} />}
          {p.onNarrow && <WidthProbe onNarrow={p.onNarrow} />}
        </ComposedChart>
      </ChartContainer>
    </div>
  )
}

export function LiquidityChart({ shape, w }: { shape: ChartSet['shape']; w: Window }) {
  const [narrow, setNarrow] = useState(false)
  const [unplaced, setUnplaced] = useState<Unplaced>({})
  const [listed, setListed] = useState<string[]>([])
  const onBands = useCallback((texts: string[]) => setListed((p) => (p.join('\n') === texts.join('\n') ? p : texts)), [])
  const reports = { main: useReport(setUnplaced, 'main'), srf: useReport(setUnplaced, 'srf'), rrp: useReport(setUnplaced, 'rrp') }
  const waterfall = shape === 'waterfall'
  const steps = waterfall ? stepRows(w.series) : []
  const domain = waterfall ? stepDomain(steps) : undefined
  const data = waterfall && domain ? clampEnds(steps, domain[0]) : dayRows(w)
  const side = shape === 'line' ? w.series.filter((s) => (SIDE_KEYS as readonly string[]).includes(s.key)) : []
  const main = w.series.filter((s) => !side.includes(s))
  const sideKeys = side.map((s) => s.key)
  // Each panel draws its own series and the markers that name it; the shared days keep the panels aligned.
  const mainW: Window = { ...w, series: main, markers: w.markers.filter((m) => m.series === undefined || !sideKeys.includes(m.series)) }
  const sideW = (s: Series): Window => ({ ...w, series: [s], bands: [], ref_lines: [], shade_days: [], gaps: [], markers: w.markers.filter((m) => m.series === s.key) })
  const colorFor = (s: Series) => colorOf(w.series.indexOf(s), s.key)
  const mainVals = main.flatMap((s) => pts(s.points).map(([, v]) => Number(v)))
  const barTicks = shape === 'bars' && mainVals.length > 0 ? barsTicks(w, [loOf(mainVals), hiOf(mainVals)]) : undefined
  const left = Object.values(unplaced).flat()
  const notes = waterfall ? w.markers.map((m) => m.text) : [...(narrow ? w.markers.filter((m) => m.kind !== 'now').map((m) => m.text) : []), ...left]
  const bandNotes = w.bands.filter((b) => b.kind === undefined || listed.includes(b.label)).map((b) => b.label)
  const rrp = side.find((s) => s.key === 'rrp')
  const rrpAxis = rrp ? zeroAxis(hiOf(pts(rrp.points).map(([, v]) => Number(v)))) : undefined
  const kinded = shape !== 'bars' && w.bands.some((b) => b.kind !== undefined)
  return (
    <div data-chart-body>
      <Panel
        panel="main"
        data={data}
        w={mainW}
        series={main}
        shape={shape}
        colors={main.map(colorFor)}
        domain={domain ?? spanDomain(mainW, shape)}
        ticks={barTicks}
        height={side.length > 0 ? 'h-40' : kinded ? 'h-72' : 'h-48'}
        showX={side.length === 0}
        waterfall={waterfall}
        narrow={narrow}
        onNarrow={setNarrow}
        onUnplaced={reports.main}
        onBands={onBands}
        unit={w.unit}
        days={data.length}
      />
      {side.map((s, i) => (
        <Panel
          key={s.key}
          panel={s.key}
          data={data}
          w={sideW(s)}
          series={[s]}
          shape={shape}
          colors={[colorFor(s)]}
          domain={s.key === 'rrp' ? rrpAxis?.domain : undefined}
          ticks={s.key === 'rrp' ? rrpAxis?.ticks : undefined}
          height={s.key === 'rrp' ? 'h-24' : 'h-20'}
          showX={i === side.length - 1}
          narrow={narrow}
          onUnplaced={reports[s.key as (typeof SIDE_KEYS)[number]]}
          unit=""
          days={data.length}
        />
      ))}
      {waterfall && narrow && <StepList rows={steps} />}
      {waterfall && <TermHelp series={w.series} />}
      <RefNotes texts={[...new Set([...bandNotes, ...w.ref_lines.map((r) => r.label)])]} />
      <Notes texts={notes} />
    </div>
  )
}
