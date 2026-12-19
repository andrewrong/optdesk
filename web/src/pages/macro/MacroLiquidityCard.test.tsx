import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import { MacroPage } from '@/pages/macro/MacroPage'
import { TopNav } from '@/shell/TopNav'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
vi.stubGlobal(
  'ResizeObserver',
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
)
const golden = () =>
  JSON.parse(
    readFileSync(
      path.resolve(import.meta.dirname, '../../../../contracts/fixtures/page.macro_page.v4.golden.json'),
      'utf8',
    ),
  )
const CARD = { headline: '资金面状态：正常。准备金 29,195 亿美元（2026-12-16）。', href: '/liquidity', state_word: '正常' }

let root: Root | undefined
let host: HTMLElement
async function show(node: React.ReactNode) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(node)
  })
}
afterEach(async () => {
  await act(async () => root?.unmount())
  host.remove()
})

it('shows 流动性 under 市场 in the top nav', async () => {
  // covers: A4
  await show(<TopNav />)
  const trigger = [...host.querySelectorAll('button')].find((b) => b.textContent?.includes('市场'))!
  await act(async () => {
    trigger.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0, ctrlKey: false }))
  })
  const links = [...document.querySelectorAll('a')].map((a) => [a.textContent, a.getAttribute('href')])
  expect(links).toContainEqual(['流动性', '/liquidity'])
})

it('renders the liquidity_card of the macro page as a link to /liquidity', async () => {
  // covers: A4
  await show(<MacroPage payload={{ ...golden(), liquidity_card: CARD }} />)
  const card = host.querySelector<HTMLAnchorElement>('[data-liquidity-card]')!
  expect(card.getAttribute('href')).toBe('/liquidity')
  expect(card.textContent).toContain('正常')
  expect(card.textContent).toContain(CARD.headline)
})

it('no longer renders the old liquidity block', async () => {
  // covers: A4
  await show(<MacroPage payload={{ ...golden(), liquidity_card: CARD }} />)
  expect(host.querySelector('[data-liquidity]')).toBeNull()
})
