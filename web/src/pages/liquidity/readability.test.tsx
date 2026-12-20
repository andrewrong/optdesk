import { act, cloneElement, type ReactElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import type { LiquidityPage as Vm } from '@/generated/liquidity_page.v1'
import { LiquidityPage } from './LiquidityPage'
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

const vm = vmJson as unknown as Vm
let root: Root | undefined
let host: HTMLElement | undefined
afterEach(async () => {
  await act(async () => root?.unmount())
  host?.remove()
})
async function show() {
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
const GREY = /grey|gray|muted|chart-[2-5]\b/

it('reverse repo has its own panel', async () => {
  // covers: A6
  const el = await show()
  const a1 = chartEl(el, 'a1')
  const own = a1.querySelector('[data-panel="rrp"]')
  expect(own).not.toBeNull()
  expect(own!.querySelector('.series-rrp')).not.toBeNull()
  expect(own!.querySelector('.series-reserves')).toBeNull()
  expect(own!.querySelectorAll('.recharts-yAxis').length).toBe(1)
  const main = a1.querySelector('[data-panel="main"]')!
  expect(main.querySelector('.series-reserves')).not.toBeNull()
  expect(main.querySelector('.series-rrp')).toBeNull()
  // the panel comes below the main one
  expect(main.compareDocumentPosition(own!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  // two colours, different from each other, neither of them grey
  const colour = (root: Element, key: string) => root.querySelector(`.series-${key} .recharts-line-curve`)!.getAttribute('stroke')!
  const a = colour(main, 'reserves')
  const b = colour(own!, 'rrp')
  expect(a).not.toBe(b)
  expect(a).not.toMatch(GREY)
  expect(b).not.toMatch(GREY)
  const swatches = [...a1.querySelectorAll('[data-legend] [data-legend-swatch]')].map((s) => (s as HTMLElement).style.backgroundColor)
  expect(swatches).toEqual([a, b])
  // the markers of the repo sit in its panel, the reserves ones in the main panel
  expect(own!.querySelector('[data-marker-labels]')!.textContent).toContain('隔夜逆回购')
  expect(main.querySelector('[data-marker-labels]')!.textContent).not.toContain('隔夜逆回购')
})

it('waterfall tooltip explains the term', async () => {
  // covers: A7
  const el = await show()
  const b1 = chartEl(el, 'b1')
  // under the chart, every term in words, open by default
  const help = b1.querySelector('details[data-term-help]') as HTMLDetailsElement
  expect(help.open).toBe(true)
  expect(help.querySelector('summary')!.textContent).toBe('每一项是什么意思')
  const terms = [...help.querySelectorAll('[data-term]')].map((t) => t.textContent)
  const vmTerms = chartVm('b1').series.filter((s) => s.note)
  expect(vmTerms.length).toBe(6)
  expect(terms).toEqual(vmTerms.map((s) => `${s.label}${s.note}`))
  // the pointer on the Treasury account bar
  vi.useFakeTimers({ toFake: ['requestAnimationFrame', 'cancelAnimationFrame'] })
  const wrapper = b1.querySelector('.recharts-wrapper')!
  await act(async () => {
    wrapper.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 300, clientY: 80 }))
    vi.advanceTimersByTime(50)
  })
  vi.useRealTimers()
  const tip = b1.querySelector('[data-waterfall-tip]')!
  expect(tip).not.toBeNull()
  const text = tip.textContent ?? ''
  expect(text).toContain('财政部TGA')
  expect(text).toContain('−1,014')
  expect(text).toContain('准备金从 30,495 变到 29,481')
  expect(text).toContain(vmTerms.find((s) => s.key === 'tga')!.note!)
  expect(text).not.toMatch(/\d\.\d/)
})

function chartVm(id: string) {
  const set = vm.questions.flatMap((q) => q.charts).find((c) => c.id === id)!
  return set.windows[set.default_window]!
}

it('gaps and reference ranges are drawn', async () => {
  // covers: A8
  const el = await show()
  const a2 = chartEl(el, 'a2')
  const areas = [...a2.querySelectorAll('.recharts-reference-area-rect')]
  expect(areas.length).toBe(5)
  const fills = areas.map((r) => `${r.getAttribute('fill')}`)
  expect(new Set(fills).size).toBe(5)
  const text = a2.querySelector('[data-panel="main"]')!.textContent ?? ''
  for (const b of chartVm('a2').bands) expect(text).toContain(b.label)

  await pick(el, 'd1', '5y')
  const d1 = chartEl(el, 'd1')
  const gap = d1.querySelectorAll('.recharts-reference-area-rect')
  expect(gap.length).toBe(1)
  expect(d1.querySelector('[data-panel="main"]')!.textContent).toContain('这段没有高收益债数据')
  await pick(el, 'd1', '2y')
  expect(chartEl(el, 'd1').querySelectorAll('.recharts-reference-area-rect').length).toBe(0)
})
