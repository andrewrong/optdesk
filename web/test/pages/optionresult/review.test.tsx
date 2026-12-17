// The review blocks of the option result page: drawn as sent when present, absent otherwise.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it } from 'vitest'
import { OptionResultView } from '@/pages/optionresult/view'
import type { Payload } from '@/types/option_result_page'
import { ok } from './fixtures/ok'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
let root: Root | undefined
let host: HTMLElement
async function show(payload: Payload): Promise<void> {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<OptionResultView payload={payload} />)
  })
}
afterEach(async () => {
  await act(async () => root?.unmount())
  root = undefined
  host?.remove()
})

const withReview = {
  ...ok,
  win_rate: { title: 'WinTitle', value: 'WinValue 62%', note: 'WinNote' },
  by_underlying: {
    title: 'ByTitle',
    note: 'ByNote',
    headers: ['ByH1', 'ByH2'],
    rows: [['AAPL', 'ByCell1']],
  },
  early_vs_hold: {
    title: 'EarlyTitle',
    note: 'EarlyNote',
    headers: ['EH1', 'EH2'],
    rows: [['EarlyCell1', 'EarlyCell2']],
    summary: ['EarlySummary USD'],
  },
  trades: {
    title: 'TradesTitle',
    note: 'TradesNote',
    headers: ['TH1', 'TH2'],
    rows: [['TradeCell1', 'TradeCell2']],
  },
}

it('shows the review blocks in order, trades folded', async () => {
  // covers: A1
  await show(withReview as unknown as Payload) // generated Rows type is a flat tuple
  const text = host.textContent ?? ''
  const order = ['WinValue 62%', 'ByTitle', 'EarlyTitle', 'TradesTitle']
  const at = order.map((s) => text.indexOf(s))
  expect(at.every((i) => i >= 0)).toBe(true)
  expect([...at].sort((a, b) => a - b)).toEqual(at)
  for (const s of ['WinNote', 'ByH1', 'ByCell1', 'EarlyCell2', 'EarlySummary USD', 'TH2', 'TradeCell1'])
    expect(text).toContain(s)
  const fold = host.querySelector('details[data-review="trades"]')
  expect(fold?.hasAttribute('open')).toBe(false)
  expect(fold?.textContent).toContain('TradeCell1')
})

it('leaves the page unchanged without review blocks', async () => {
  await show(ok)
  expect(host.querySelector('[data-review]')).toBeNull()
  expect(host.textContent).not.toContain('WinTitle')
})
