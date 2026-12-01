// The global assets block prints the producer's texts, and the gap text where there is no figure.
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it } from 'vitest'
import { GlobalAssets } from '@/pages/market_state/GlobalAssets'
import type { GlobalAssets as Block } from '@/generated/market_state_page.v2'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const block: Block = {
  title: 'Global assets',
  day_text: 'Closes of 2026-11-13',
  rows: [
    {
      symbol: 'SPY',
      label: 'Stocks',
      day: { kind: 'value', value: 0.5, text: '+0.5%', unit: 'percent' },
      five_day: { kind: 'value', value: -1.25, text: '−1.25%', unit: 'percent' },
    },
    {
      symbol: 'GLD',
      label: 'Gold',
      day: { kind: 'gap', reason: 'no_data', text: 'Gold 1-day change: no data stored' },
      five_day: { kind: 'gap', reason: 'no_data', text: 'Gold 5-day change: no data stored' },
    },
  ],
}

it('shows a row per asset with its texts and the gap reason', async () => {
  const host = document.createElement('div')
  document.body.appendChild(host)
  const root = createRoot(host)
  await act(async () => {
    root.render(<GlobalAssets block={block} />)
  })
  expect(host.querySelectorAll('[data-global-asset]').length).toBe(2)
  expect(host.querySelector('[data-global-asset="SPY"]')?.textContent).toContain('+0.5%')
  expect(host.querySelector('[data-global-asset="GLD"] [data-cell="five_day"]')?.textContent).toBe('Gold 5-day change: no data stored')
  await act(async () => root.unmount())
  host.remove()
})
