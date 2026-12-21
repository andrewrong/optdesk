import { act, cloneElement, type ReactElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import type { LiquidityPage as Vm } from '@/generated/liquidity_page.v1'
import { LiquidityPage } from './LiquidityPage'
import { spanDomain, zeroAxis } from './chartLayout'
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
async function show(width: number) {
  size.width = width
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host!)
    root.render(<LiquidityPage payload={vm} />)
  })
  return host
}
const chartEl = (el: HTMLElement, id: string) => el.querySelector(`[data-chart="${id}"]`)!
async function pick(el: HTMLElement, id: string, window: string) {
  await act(async () => chartEl(el, id).querySelector<HTMLElement>(`[data-window="${window}"]`)!.click())
}
const windowOf = (id: string, w: string) => vm.questions.flatMap((q) => q.charts).find((c) => c.id === id)!.windows[w as '2y']!

type Box = { x: number; y: number; w: number; h: number }
function box(t: Element): Box {
  const x = Number(t.getAttribute('x'))
  const y = Number(t.getAttribute('y'))
  const w = (t.textContent ?? '').length * 11
  const a = t.getAttribute('text-anchor')
  return { x: a === 'end' ? x - w : a === 'middle' ? x - w / 2 : x, y: y - 11, w, h: 14 }
}
const hit = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h

for (const width of [1440, 390]) {
  it(`band labels do not overlap at ${width}`, async () => {
    // covers: A2
    const el = await show(width)
    await pick(el, 'a2', '2y')
    const chart = chartEl(el, 'a2')
    const drawn = [...chart.querySelectorAll('[data-band-label]')]
    const marks = [...chart.querySelectorAll('[data-marker-labels] text')]
    const boxes = [...drawn, ...marks].map(box)
    boxes.forEach((a, i) => boxes.slice(i + 1).forEach((b) => expect(hit(a, b)).toBe(false)))
    // a band whose text is not drawn is listed under the chart
    const notes = chart.querySelector('[data-ref-notes]')?.textContent ?? ''
    const drawnText = drawn.map((d) => d.textContent)
    for (const b of windowOf('a2', '2y').bands.filter((b) => b.kind)) {
      expect(drawnText.includes(b.label) || notes.includes(b.label), b.label).toBe(true)
    }
    if (width === 1440) expect(drawn.length).toBeGreaterThan(0)
    // the axis reaches the outer edge of the reference and of the data, no further (jsdom draws no tick text)
    const w = windowOf('a2', '2y')
    expect(spanDomain(w, 'line')([11.5, 13.7])).toEqual([7, 16])
  })
}

it('same reference text is listed once', async () => {
  // covers: A3
  const el = await show(800)
  await pick(el, 'b2', '2y')
  const chart = chartEl(el, 'b2')
  const w = windowOf('b2', '2y')
  expect(w.ref_lines).toHaveLength(2)
  expect(w.ref_lines[0]!.label).toBe(w.ref_lines[1]!.label)
  const items = [...chart.querySelectorAll('[data-ref-notes] li')].map((li) => li.textContent)
  expect(items.filter((t) => t === w.ref_lines[0]!.label)).toHaveLength(1)
  const dashed = [...chart.querySelectorAll('.recharts-reference-line-line')].filter((l) => l.getAttribute('y1') === l.getAttribute('y2'))
  expect(dashed).toHaveLength(2)
})

it('reverse repo ticks are round', () => {
  // covers: A4
  for (const high of [98.71, 1059.93, 1851.44, 2506.01, 16992.77, 0.4]) {
    const { domain, ticks } = zeroAxis(high)
    expect(domain[0]).toBe(0)
    expect(domain[1]).toBeGreaterThanOrEqual(high)
    expect(ticks[0]).toBe(0)
    expect(ticks[ticks.length - 1]).toBe(domain[1])
    for (const t of ticks) expect(Number.isInteger(t), `${high}: ${t}`).toBe(true)
  }
  expect(zeroAxis(2506.01).ticks).toEqual([0, 1000, 2000, 3000])
})
