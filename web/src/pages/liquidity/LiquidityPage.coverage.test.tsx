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
async function show() {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<LiquidityPage payload={vm} />)
  })
}
afterEach(async () => {
  await act(async () => root?.unmount())
  host.remove()
})

it('renders the hero: state word, headline, footer and the three evidence cards', async () => {
  // covers: A1
  await show()
  const text = host.textContent ?? ''
  for (const t of [vm.title, vm.hero.state, vm.hero.headline, vm.hero.footer]) expect(text).toContain(t)
  expect(host.querySelectorAll('[data-hero-card]')).toHaveLength(3)
  for (const card of vm.hero.cards) {
    for (const t of [card.title, card.value, card.note ?? '']) expect(text).toContain(t)
  }
  // each card draws its sparkline
  expect(host.querySelectorAll('[data-hero-card] svg').length).toBeGreaterThanOrEqual(3)
})

it('renders every question title and summary, in order q1..q5', async () => {
  // covers: A1
  await show()
  const blocks = [...host.querySelectorAll('[data-question]')]
  expect(blocks.map((b) => b.getAttribute('data-question'))).toEqual(['q1', 'q2', 'q3', 'q4', 'q5'])
  vm.questions.forEach((q, i) => {
    expect(blocks[i]!.textContent).toContain(q.title)
    expect(blocks[i]!.textContent).toContain(q.summary)
  })
})

it('renders the texts of the default window of every chart and one graphic per series', async () => {
  // covers: A1
  await show()
  for (const q of vm.questions) {
    for (const chart of q.charts) {
      const block = host.querySelector(`[data-chart="${chart.id}"]`)!
      expect(block, chart.id).not.toBeNull()
      const w = chart.windows[chart.default_window]!
      const text = block.textContent ?? ''
      for (const t of [chart.title, w.summary, w.unit]) expect(text, `${chart.id} ${t}`).toContain(t)
      for (const m of w.markers) expect(text, m.text).toContain(m.text)
      for (const b of w.bands) expect(text, b.label).toContain(b.label)
      for (const r of w.ref_lines) expect(text, r.label).toContain(r.label)
      for (const s of w.series) {
        // red-green charts name their two colours in the legend, not their series
        if (chart.shape !== 'bars' && chart.shape !== 'waterfall') expect(text, s.label).toContain(s.label)
        expect(block.querySelector(`.series-${s.key}`), `${chart.id}/${s.key}`).not.toBeNull()
      }
      expect(block.querySelectorAll('[data-shade-day]')).toHaveLength(w.shade_days.length)
      for (const e of w.evidence) expect(text).toContain(e.series)
    }
  }
})

it('renders every calendar row of q5 with its text', async () => {
  // covers: A1
  await show()
  const q5 = vm.questions.find((q) => q.id === 'q5')!
  const rows = [...host.querySelectorAll('[data-question="q5"] [data-calendar-row]')]
  expect(rows).toHaveLength(q5.calendar!.length)
  q5.calendar!.forEach((c, i) => {
    expect(rows[i]!.textContent).toContain(c.text)
  })
})
