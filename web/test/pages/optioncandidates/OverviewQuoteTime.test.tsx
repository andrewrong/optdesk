// Where the option quotes came from and when (R-optdesk-396): the scan span and the summary at the head of the page,
// the quote-time column of the company table and the head of each group, all without hovering.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { OptionCandidatesPage } from '@/pages/candidates/OptionCandidatesPage'
import { ok } from './fixtures/ok'
import { withOverview } from './fixtures/overview'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
let root: Root | undefined
let host: HTMLElement | undefined
afterEach(async () => {
  await act(async () => root?.unmount())
  root = undefined
  host?.remove()
})

const text = (el: Element | null | undefined) => el?.textContent ?? ''

function payload() {
  const tiers = structuredClone(withOverview)
  const overview = tiers.overview!
  overview.default_tier = 'all'
  // CCC's one row is in range, so that its group is drawn.
  const ccc = overview.groups[1]!
  ccc.rows[0] = { ...ccc.rows[0]!, in_range: true, out_reason: null }
  Object.assign(overview.companies[0]!, { quote_short: 'q 今日 22:52', quote_text: 'q 今日开盘扫描 22:52', quote_eod: false })
  Object.assign(overview.companies[1]!, { quote_short: 'q 昨收 12-23', quote_text: 'q 收盘价 12-23', quote_eod: true })
  overview.texts.company_columns.splice(3, 0, { id: 'quote_time', label: 'q 报价时间' })
  overview.texts.group_labels.splice(1, 0, { id: 'quote', label: 'q 报价' })
  overview.texts.quote_summary = 'q 候选算于 12-24 23:12，用今日开盘扫描 1 家'
  const scan = { market: 'us', planned: 10, captured: 10, percent: 100, state: 'ended', missing: 0, time_text: 'q 12-24 22:35–23:09' }
  return { ...ok, computed_at: '2026-12-24T23:12:00+08:00', short_put_tiers: tiers, scan_progress: [scan] }
}

describe('quote source and time', () => {
  it('TestQuoteTimeVisible', async () => {
    // covers: A6
    host = document.createElement('div')
    document.body.append(host)
    await act(async () => {
      root = createRoot(host!)
      root.render(<OptionCandidatesPage payload={payload() as never} />)
    })
    const header = host.querySelector('[data-header]')!
    expect(text(header.querySelector('[data-scan-progress="us"]'))).toContain('q 12-24 22:35–23:09')
    expect(text(header.querySelector('[data-quote-summary]'))).toBe('q 候选算于 12-24 23:12，用今日开盘扫描 1 家')
    expect(text(header.querySelector('[data-computed-at]'))).toBe('候选算于 2026-12-24 23:12')

    const table = host.querySelector('[data-overview-companies] table')!
    expect([...table.querySelectorAll('thead th')].map(text)[3]).toBe('q 报价时间')
    const cells = [...table.querySelectorAll('tbody tr')].map((tr) => tr.querySelectorAll('td')[3]!)
    expect(cells.map(text)).toEqual(['q 今日 22:52', 'q 昨收 12-23'])
    expect(cells.map((c) => c.classList.contains('text-warn'))).toEqual([false, true])

    const quotes = [...host.querySelectorAll('[data-overview-head] [data-quote]')]
    expect(quotes.map(text)).toEqual(['q 今日开盘扫描 22:52', 'q 收盘价 12-23'])
    expect(quotes.map((q) => q.classList.contains('text-warn'))).toEqual([false, true])
    expect(text(quotes[0]!.parentElement)).toBe('q 报价 q 今日开盘扫描 22:52')
  })
})
