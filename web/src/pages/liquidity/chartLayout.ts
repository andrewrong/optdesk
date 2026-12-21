// Layout arithmetic of the liquidity charts: axis windows, number text and label places. Plain comparisons and string
// work only: the no-compute rule keeps Math and locale formatting out of src.

export const lo2 = (a: number, b: number) => (a < b ? a : b)
export const hi2 = (a: number, b: number) => (a > b ? a : b)
export const loOf = (xs: readonly number[]) => xs.reduce(lo2)
export const hiOf = (xs: readonly number[]) => xs.reduce(hi2)
export const floorOf = (v: number) => (v % 1 === 0 || v > 0 ? v - (v % 1) : v - (v % 1) - 1)
export const clamp = (v: number, a: number, b: number) => hi2(a, lo2(v, b))

// A round tick step (1, 2 or 5 times a power of ten) near the wanted one.
export function niceStep(raw: number): number {
  if (!(raw > 0)) return 1
  let base = 1
  while (raw / base >= 10) base *= 10
  while (raw / base < 1) base /= 10
  const m = raw / base
  return (m <= 1 ? 1 : m <= 2 ? 2 : m <= 5 ? 5 : 10) * base
}

// What the axis window of a day chart must hold besides the series: markers, reference lines and bands.
export type Annotated = {
  markers: readonly { value: number }[]
  ref_lines: readonly { value: number }[]
  bands: readonly { from: number; to: number; kind?: string }[]
}

// Bars window: a tenth of room each side, ends snapped outward to round numbers; the coarsest round step whose window
// stays within 1.4 times the span of what must be shown wins, else the unrounded padded window.
function barsWindow(lo: number, hi: number): [number, number] {
  const span = hi - lo || 1
  const padded: [number, number] = [lo - span * 0.1, hi + span * 0.1]
  let step = niceStep(span / 3)
  for (let i = 0; i < 12; i++) {
    const a = floorOf(padded[0] / step) * step
    const b = -floorOf(-padded[1] / step) * step
    if (b - a <= span * 1.4) return [a, b]
    // next finer 1-2-5 step
    step = niceStep(step * 0.4)
  }
  return padded
}

// Axis window of a day chart: the data's own range widened to hold every marker, reference line and band, with room
// above and below so a marker's point and its text both stay inside the plot area.
export function spanDomain(w: Annotated, shape: string) {
  const extra = [...w.markers.map((m) => m.value), ...w.ref_lines.map((r) => r.value), ...w.bands.flatMap((b) => [b.from, b.to])]
  return ([dMin, dMax]: readonly [number, number]): [number, number] => {
    const lo = loOf([dMin, shape === 'bars' ? 0 : dMin, ...extra])
    const hi = hiOf([dMax, shape === 'bars' ? 0 : dMax, ...extra])
    // Reference ranges that carry a kind decide the axis: it sits on their outer edges (and the data's), no room added.
    if (shape !== 'bars' && w.bands.some((b) => b.kind !== undefined)) return [lo, hi]
    // Bars stand on zero and the window hugs the data: a tenth of room above and below, no rounding to a coarse step.
    if (shape === 'bars') return barsWindow(lo, hi)
    const pad = (hi - lo) * 0.14 || 1
    const step = niceStep((hi - lo + 2 * pad) / 4)
    // A stacked area of non-negative data stands on zero.
    const floor = shape === 'stack_area' && lo >= 0 ? 0 : floorOf((lo - pad) / step) * step
    return [floor, -floorOf(-(hi + pad) / step) * step]
  }
}

// Axis of a panel that stands on zero: the top is the highest value rounded up to a round whole step, and the ticks are
// the whole multiples of that step, so no tick shows a decimal.
export function zeroAxis(high: number): { domain: [number, number]; ticks: number[] } {
  const step = hi2(1, niceStep(high / 3))
  const top = -floorOf(-high / step) * step || step
  const ticks: number[] = []
  for (let k = 0; k * step <= top; k++) ticks.push(k * step)
  return { domain: [0, top], ticks }
}

// Y ticks of a bars chart: multiples of one round step, 0 among them, four or five of them inside the window.
export function barsTicks(w: Annotated, data: readonly [number, number]): number[] {
  const [a, b] = spanDomain(w, 'bars')(data)
  const step = niceStep((b - a) / 5)
  const ticks: number[] = []
  for (let k = -floorOf(-a / step); k * step <= b; k++) ticks.push(k * step)
  return ticks
}

// Thousands separators and at most `digits` decimals, from the number's own text.
export function fmt(v: number, digits: number): string {
  const scale = 10 ** digits
  const neg = v < 0
  const whole = String(floorOf((neg ? -v : v) * scale + 0.5)).padStart(digits + 1, '0')
  const int = whole.slice(0, whole.length - digits)
  const frac = whole.slice(whole.length - digits).replace(/0+$/, '')
  const grouped = int.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  return `${neg && (+int > 0 || frac) ? '-' : ''}${grouped}${frac ? '.' + frac : ''}`
}

export const signed = (v: number, digits = 2) => `${v > 0 ? '+' : v < 0 ? '−' : ''}${fmt(v < 0 ? -v : v, digits)}`

export type Box = { x: number; y: number; w: number; h: number }
export type LabelIn = { text: string; x: number; y: number }
export type LabelOut = { x: number; y: number; anchor: 'start' | 'middle' | 'end' }

const hit = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
const inside = (b: Box, area: Box) => b.x >= area.x && b.x + b.w <= area.x + area.w && b.y >= area.y && b.y + b.h <= area.y + area.h

// Where each label's text goes (x, baseline y, anchor), given the dot it names, the boxes already taken by reference
// labels and data, and the plot area. Each label tries, in turn, above the dot, below it, then further up and down and
// to either side of the dot, and takes the first place that is inside the plot and clear of every box taken so far;
// when none is free it gets null: the caller lists that text under the chart instead of drawing it.
export function placeLabels(items: readonly LabelIn[], taken: readonly Box[], area: Box): (LabelOut | null)[] {
  const placed: Box[] = [...taken]
  return items.map((it) => {
    const tries: LabelOut[] = []
    for (const dy of [-10, 18, -26, 34, -42, 50, -58, 66]) {
      for (const anchor of ['middle', 'start', 'end'] as const) tries.push({ x: it.x + (anchor === 'start' ? 8 : anchor === 'end' ? -8 : 0), y: it.y + dy, anchor })
    }
    const fits = (t: LabelOut) => {
      const box = labelBox(it.text, t)
      return inside(box, area) && !placed.some((p) => hit(p, box))
    }
    const shifted = (t: LabelOut): LabelOut => {
      const box = labelBox(it.text, t)
      const dx = clamp(box.x, area.x, area.x + area.w - box.w) - box.x
      return { ...t, x: t.x + dx, y: clamp(t.y, area.y + 11, area.y + area.h - 3) }
    }
    const pick = tries.map(shifted).find(fits)
    if (pick) placed.push(labelBox(it.text, pick))
    return pick ?? null
  })
}

// Small boxes along a polyline of pixel points, close enough that a label box cannot slip between two of them.
export function lineBoxes(pts: readonly { x: number; y: number }[]): Box[] {
  const out: Box[] = []
  const gap = 4
  pts.forEach((p, i) => {
    const q = pts[i + 1]
    const dx = q ? q.x - p.x : 0
    const dy = q ? q.y - p.y : 0
    const n = floorOf((dx < 0 ? -dx : dx) / gap + (dy < 0 ? -dy : dy) / gap) + 1
    for (let k = 0; k < (q ? n : 1); k++) out.push({ x: p.x + (dx * k) / n - 2, y: p.y + (dy * k) / n - 2, w: 4, h: 4 })
  })
  return out
}

// The box a label's text takes: 11px per character wide (the widest, CJK), 14px high, around its anchor.
export function labelBox(text: string, at: LabelOut): Box {
  const w = text.length * 11
  const x = at.anchor === 'start' ? at.x : at.anchor === 'end' ? at.x - w : at.x - w / 2
  return { x, y: at.y - 11, w, h: 14 }
}

// Where the text of each reference range goes: at the left edge, inside its own range, when the range is tall enough for
// a line of text (16 pixels) and the chart is wide; else null, and the text is listed under the chart.
export function bandSpots(bands: readonly { from: number; to: number; kind?: string }[], yAt: (v: number) => number, area: Box, narrow: boolean): (LabelOut | null)[] {
  return bands.map((b) => {
    if (b.kind === undefined || narrow) return null
    const top = lo2(yAt(b.from), yAt(b.to))
    const bottom = hi2(yAt(b.from), yAt(b.to))
    if (bottom - top < 16) return null
    return { x: area.x + 6, y: top + 13, anchor: 'start' }
  })
}
