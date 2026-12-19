import { act, cloneElement, type ReactElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import type { LiquidityPage as Vm } from '@/generated/liquidity_page.v1'
import { LiquidityChart, type Window } from './LiquidityChart'
import { pts } from './points'
import vmJson from './testdata/liquidity_page_vm.json'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
vi.mock('recharts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('recharts')>()
  return {
    ...actual,
    ResponsiveContainer: ({ children }: { children: ReactElement<{ width: number; height: number }> }) => (
      <div style={{ width: 800, height: 400 }}>{cloneElement(children, { width: 800, height: 400 })}</div>
    ),
  }
})
vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })

const chartC = (vmJson as unknown as Vm).questions.flatMap((q) => q.charts).find((c) => c.id === 'c')!
const base = chartC.windows[chartC.default_window]!
let root: Root | undefined
let host: HTMLElement | undefined
afterEach(async () => {
  await act(async () => root?.unmount())
  host?.remove()
})
async function draw(w: Window) {
  host?.remove()
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host!)
    root.render(<LiquidityChart shape="line" w={w} />)
  })
  return host
}
// jsdom draws no tick text; the marker texts sit at the pixel rows of the spread axis, so they move when the axis does.
const rows = (el: Element) => [...el.querySelectorAll('[data-marker-labels] text')].map((t) => t.getAttribute('y'))

it('srf panel: srf is drawn in its own small chart and does not move the spread axis', async () => {
  // covers: A1
  const plain = await draw(base)
  const loud = await draw({
    ...base,
    series: base.series.map((s) => (s.key === 'srf' ? { ...s, points: pts(s.points).map(([d, v]) => [d, v * 1000 + 50000]) } : s)),
  } as Window)
  const small = loud.querySelector('[data-panel="srf"]')
  expect(small).not.toBeNull()
  expect(small!.querySelector('.series-srf')).not.toBeNull()
  expect(small!.querySelectorAll('.recharts-yAxis').length).toBe(1)
  const main = loud.querySelector('[data-panel="main"]')!
  expect(main.querySelector('.series-srf')).toBeNull()
  expect(main.querySelector('.series-spread')).not.toBeNull()
  const before = rows(plain.querySelector('[data-panel="main"]') ?? plain)
  expect(rows(main)).toEqual(before)
  expect(before.length).toBeGreaterThan(1)
})
