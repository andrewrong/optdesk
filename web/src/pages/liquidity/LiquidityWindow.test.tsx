import { act, cloneElement, type ReactElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import type { LiquidityPage as Vm } from '@/generated/liquidity_page.v1'
import { LiquidityPage } from './LiquidityPage'
import vmJson from './testdata/liquidity_page_vm.json'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
// jsdom measures every element as 0 x 0, so the responsive container gets a fixed size.
vi.mock('recharts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('recharts')>()
  return {
    ...actual,
    ResponsiveContainer: ({ children }: { children: ReactElement<{ width: number; height: number }> }) => (
      <div style={{ width: 800, height: 400 }}>{cloneElement(children, { width: 800, height: 400 })}</div>
    ),
  }
})
vi.stubGlobal(
  'ResizeObserver',
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
)
const vm = vmJson as unknown as Vm
let root: Root | undefined
let host: HTMLElement
afterEach(async () => {
  await act(async () => root?.unmount())
  host.remove()
})
async function show() {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<LiquidityPage payload={vm} />)
  })
}
const chartA2 = vm.questions[0]!.charts.find((c) => c.id === 'a2')!

it('starts on default_window and switches to the vm data of the chosen window only', async () => {
  // covers: A2
  await show()
  const block = () => host.querySelector('[data-chart="a2"]')!
  const def = chartA2.windows[chartA2.default_window]!
  expect(block().textContent).toContain(def.summary)
  const defMarkers = def.markers.map((m) => m.text)
  expect(block().querySelector('[data-window][aria-pressed=true]')!.getAttribute('data-window')).toBe('2y')

  const target = chartA2.windows['5y']!
  const only = defMarkers.filter((t) => !target.markers.some((m) => m.text === t))
  expect(only.length).toBeGreaterThan(0)
  await act(async () => {
    block().querySelector<HTMLElement>('[data-window="5y"]')!.click()
  })
  const text = block().textContent ?? ''
  expect(text).toContain(target.summary)
  for (const m of target.markers) expect(text).toContain(m.text)
  for (const t of only) expect(text).not.toContain(t)
  expect(block().querySelector('[data-window][aria-pressed=true]')!.getAttribute('data-window')).toBe('5y')
})

it('switching one chart leaves the other charts on their windows', async () => {
  // covers: A2
  await show()
  await act(async () => {
    host.querySelector<HTMLElement>('[data-chart="a2"] [data-window="1y"]')!.click()
  })
  const a1 = vm.questions[0]!.charts.find((c) => c.id === 'a1')!
  expect(host.querySelector('[data-chart="a1"]')!.textContent).toContain(a1.windows['2y']!.summary)
})

it('offers only the windows the vm has', async () => {
  // covers: A2
  await show()
  const offered = (id: string) =>
    [...host.querySelectorAll(`[data-chart="${id}"] [data-window]`)].map((b) => b.getAttribute('data-window'))
  expect(offered('a2')).toEqual(['1y', '2y', '5y', 'all'])
  expect(offered('b1')).toEqual([])
})
