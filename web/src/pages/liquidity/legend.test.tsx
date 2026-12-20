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
let host: HTMLElement
afterEach(async () => {
  await act(async () => root?.unmount())
  host.remove()
})

it('legend and evidence: each legend item has its series colour, each value at most two decimals', async () => {
  // covers: A5
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<LiquidityPage payload={vm} />)
  })
  const a1 = host.querySelector('[data-chart="a1"]')!
  const swatches = [...a1.querySelectorAll('[data-legend] [data-legend-swatch]')]
  expect(swatches.map((s) => (s as HTMLElement).style.backgroundColor)).toEqual(['var(--chart-1)', 'var(--chart-warm)'])

  const a2 = host.querySelector('[data-chart="a2"] [data-evidence]')!.textContent ?? ''
  expect(a2).toContain('11.08')
  expect(a2).not.toContain('11.076')
  const a1text = a1.querySelector('[data-evidence]')!.textContent ?? ''
  expect(a1text).toContain('29,194.73')
  expect(a1text).toContain('98.71')
})
