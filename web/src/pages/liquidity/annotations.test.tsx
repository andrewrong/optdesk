import { act, cloneElement, type ReactElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import type { LiquidityPage as Vm } from '@/generated/liquidity_page.v1'
import { LiquidityPage } from './LiquidityPage'
import vmJson from './testdata/liquidity_page_vm.json'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
const size = vi.hoisted(() => ({ width: 800 }))
vi.mock('recharts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('recharts')>()
  return {
    ...actual,
    ResponsiveContainer: ({ children }: { children: ReactElement<{ width: number; height: number }> }) => (
      <div style={{ width: size.width, height: 400 }}>{cloneElement(children, { width: size.width, height: 400 })}</div>
    ),
  }
})
vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })

const vm = vmJson as unknown as Vm
let root: Root | undefined
let host: HTMLElement | undefined
afterEach(async () => {
  await act(async () => root?.unmount())
  host?.remove()
  size.width = 800
})
async function show(payload: Vm, width = 800) {
  size.width = width
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host!)
    root.render(<LiquidityPage payload={payload} />)
  })
  return host
}

it('calendar has no day column: two columns, category and event, and no YYYY-MM-DD in a row', async () => {
  // covers: A1
  const el = await show(vm)
  const q5 = vm.questions.find((q) => q.id === 'q5')!
  const heads = [...el.querySelectorAll('[data-question="q5"] [data-calendar] thead th')].map((th) => th.textContent)
  expect(heads).toEqual(['类别', '事件'])
  const rows = [...el.querySelectorAll('[data-question="q5"] [data-calendar-row]')]
  expect(rows).toHaveLength(q5.calendar!.length)
  for (const r of rows) {
    expect(r.querySelectorAll('td')).toHaveLength(2)
    expect(r.textContent ?? '').not.toMatch(/\d{4}-\d{2}-\d{2}/)
  }
})

it('signed legend: red-green bars get 绿：增加 / 红：减少 in the bar colours, the waterfall no per-step legend', async () => {
  // covers: A3
  const el = await show(vm)
  for (const id of ['b1', 'b2']) {
    const chart = el.querySelector(`[data-chart="${id}"]`)!
    const items = [...chart.querySelectorAll('[data-signed-legend] li')]
    expect(items.map((li) => li.textContent), id).toEqual(['绿：增加', '红：减少'])
    const colours = items.map((li) => (li.querySelector('[data-legend-swatch]') as HTMLElement).style.backgroundColor)
    expect(colours, id).toEqual(['var(--success)', 'var(--down)'])
    expect(chart.querySelectorAll('[data-legend] [data-series-key]'), id).toHaveLength(0)
  }
})

it('srf title: the small standing-repo chart has a title with its name and the unit 亿美元', async () => {
  // covers: A4
  const el = await show(vm)
  const title = el.querySelector('[data-chart="c"] [data-panel="srf"] [data-panel-title]')
  expect(title).not.toBeNull()
  expect(title!.textContent).toContain('常备回购')
  expect(title!.textContent).toContain('亿美元')
})

it('line joins gaps: a line with a missing day between two points is one unbroken path', async () => {
  // covers: A5
  const el = await show(vm)
  const paths = [...el.querySelectorAll('[data-chart="c"] [data-panel="main"] .series-spread path.recharts-line-curve')]
  expect(paths.length).toBeGreaterThan(0)
  for (const p of paths) expect((p.getAttribute('d') ?? '').match(/M/g)).toHaveLength(1)
})

const values = (el: Element) => [...el.querySelectorAll('[data-chart="b1"] [data-step-value]')].map((t) => t.textContent)

it('waterfall narrow list: at 390 the steps are listed under the chart with name and change, none drawn inside', async () => {
  // covers: A2
  const el = await show(vm, 390)
  const items = [...el.querySelectorAll('[data-chart="b1"] [data-step-list] li')].map((li) => li.textContent)
  expect(items).toEqual([
    '上周三准备金 30,429.1',
    '美联储资产 +65.72',
    '财政部TGA −1,013.74',
    '外国回购池 +0.09',
    '其余逆回购 −95.9',
    '流通现金 −59.69',
    '其他（残差） −130.85',
    '本周三准备金 29,194.73',
  ])
  expect(values(el)).toEqual([])
})

it('waterfall wide: at 800 the values stay in the chart, whole numbers with thousands separators', async () => {
  // covers: A2
  const el = await show(vm, 800)
  expect(values(el)).toEqual(['30,429', '+66', '−1,014', '+0', '−96', '−60', '−131', '29,195'])
  expect(el.querySelectorAll('[data-chart="b1"] [data-step-list]')).toHaveLength(0)
})

it('marker avoids data: a marker inside a dense line is not drawn in the chart and is listed under it', async () => {
  // covers: A1
  const payload = structuredClone(vm)
  const chart = payload.questions.flatMap((q) => q.charts).find((c) => c.id === 'a2')!
  const w = chart.windows[chart.default_window]!
  const days = Array.from({ length: 60 }, (_, i) => `2026-01-${String(i + 1).padStart(2, '0')}`)
  w.series = [{ ...w.series[0]!, points: days.map((d, i) => [d, i % 2 === 0 ? 0 : 100]) } as (typeof w.series)[number]]
  w.markers = [{ day: days[30]!, value: 50, kind: 'now', text: '中间一点 50' }] as typeof w.markers
  w.ref_lines = []
  w.bands = []
  const el = await show(payload)
  const block = el.querySelector('[data-chart="a2"]')!
  expect(block.querySelector('[data-marker-labels]')!.textContent).not.toContain('中间一点 50')
  expect(block.querySelector('[data-chart-notes]')!.textContent).toContain('中间一点 50')
})

it('reference texts below: ref line texts (and the texts of bands without a kind) are listed under the chart, none drawn inside the svg', async () => {
  // covers: A2
  const el = await show(vm)
  for (const id of ['b2', 'c']) {
    const chart = vm.questions.flatMap((q) => q.charts).find((c) => c.id === id)!
    const w = chart.windows[chart.default_window]!
    const texts = [...w.bands.map((b) => b.label), ...w.ref_lines.map((r) => r.label)]
    expect(texts.length, id).toBeGreaterThan(0)
    const block = el.querySelector(`[data-chart="${id}"]`)!
    const notes = block.querySelector('[data-ref-notes]')!.textContent ?? ''
    const drawn = [...block.querySelectorAll('svg')].map((s) => s.textContent ?? '').join('')
    for (const t of texts) {
      expect(notes, t).toContain(t)
      expect(drawn, t).not.toContain(t)
    }
  }
})

it('shade width narrow: at 390 with two years of days the grey bars are at least 1 and under 6 pixels wide', async () => {
  // covers: A3
  const payload = structuredClone(vm)
  const chart = payload.questions.flatMap((q) => q.charts).find((c) => c.id === 'c')!
  const w = chart.windows['2y']!
  const start = Date.UTC(2024, 11, 19)
  const days = Array.from({ length: 730 }, (_, i) => new Date(start + i * 86400000).toISOString().slice(0, 10))
  w.series = w.series.map((s) => ({ ...s, points: days.map((d, i) => [d, i % 7]) }) as typeof s)
  w.markers = []
  w.shade_days = [days[100]!, days[400]!].map((day) => ({ day, kind: 'month_end' })) as typeof w.shade_days
  chart.default_window = '2y'
  const el = await show(payload, 390)
  const bars = [...el.querySelectorAll('[data-chart="c"] [data-shade-day]')]
  expect(bars).toHaveLength(2)
  for (const b of bars) {
    const width = Number(b.getAttribute('stroke-width'))
    expect(width).toBeGreaterThanOrEqual(1)
    expect(width).toBeLessThan(6)
  }
})
