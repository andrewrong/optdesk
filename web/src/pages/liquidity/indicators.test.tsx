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

const base = vmJson as unknown as Vm
const withIndicators: Vm = {
  ...base,
  indicators: [
    { name: '芝加哥金融状况指数', code: 'NFCI', value: '-0.52', day: '2026-12-11', change: '5日 +0.01', spark: [['2026-12-01', -0.5], ['2026-12-11', -0.52]] as never },
    { name: '隔夜融资利率', code: 'SOFR', value: '3.65%', day: null, spark: [['2026-12-01', 3.6], ['2026-12-11', 3.65]] as never },
  ],
}
let root: Root | undefined
let host: HTMLElement | undefined
afterEach(async () => {
  await act(async () => root?.unmount())
  host?.remove()
})
async function draw(vm: Vm) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host!)
    root.render(<LiquidityPage payload={vm as never} />)
  })
  return host
}

it('indicators collapsed: the last block is a closed all-indicators details', async () => {
  // covers: A1
  const el = await draw(withIndicators)
  const d = el.querySelector('details[data-indicators]') as HTMLDetailsElement | null
  expect(d).not.toBeNull()
  expect(d!.open).toBe(false)
  expect(d!.querySelector('summary')!.textContent).toBe('全部指标 · 查具体数时再打开')
  expect(el.querySelector('[data-page]')!.lastElementChild).toBe(d)
})

it('indicators rows: one row per indicator with name, code, value, day, change and spark', async () => {
  // covers: A2
  const el = await draw(withIndicators)
  const rows = el.querySelectorAll('details[data-indicators] [data-indicator-row]')
  expect(rows.length).toBe(2)
  const first = rows[0]!.textContent!
  for (const s of ['芝加哥金融状况指数', 'NFCI', '-0.52', '2026-12-11', '5日 +0.01']) expect(first).toContain(s)
  expect(rows[0]!.querySelector('[data-spark]')).not.toBeNull()
  expect(rows[1]!.textContent).toContain('SOFR')
  expect(el.querySelector('details[data-indicators]')!.textContent).toContain('NFCI、STLFSI4 每周会被发布方重估，只供查看')
})

it('indicators absent: no block without indicators', async () => {
  // covers: A3
  const el = await draw(base)
  expect(el.querySelector('details[data-indicators]')).toBeNull()
  expect(el.textContent).not.toContain('全部指标')
})
