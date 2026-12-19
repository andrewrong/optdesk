// covers: A1
// A stale spot with a quote time reads in Chinese: "现价已过时" and "期权报价 <time>"; no "stale" or "quotes".
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it } from 'vitest'
import { CompanyStrip } from '@/pages/candidates/CompanyStrip'
import { stripLabels, withNull } from '../../../test/pages/optioncandidates/fixtures/valueline'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
let root: Root | undefined
let host: HTMLElement
afterEach(async () => {
  await act(async () => root?.unmount())
  root = undefined
  host?.remove()
})

it('TestStaleSpotAndQuoteTimeInChinese', async () => {
  const company = { ...withNull, spot_text: '123.4', spot_stale: true, quote_at: '09:45' }
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<CompanyStrip company={company} labels={stripLabels} />)
  })
  expect(host.querySelector('[data-spot-stale]')!.textContent?.trim()).toBe('现价已过时')
  expect(host.querySelector('[data-quote-at]')!.textContent?.trim()).toBe('期权报价 09:45')
  expect(host.textContent).not.toMatch(/stale|quotes/)
})
