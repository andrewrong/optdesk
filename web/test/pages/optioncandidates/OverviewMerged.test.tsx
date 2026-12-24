// The overview and the company blocks merged into one (R-optdesk-395): with an overview the page draws no company
// block; the overview carries the row details, the re-capture buttons and the facts of the blocks.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { RecaptureProvider } from '@/pages/candidates/Recapture'
import { TierView } from '@/pages/candidates/TierView'
import { withOverview } from './fixtures/overview'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
let root: Root | undefined
let host: HTMLElement | undefined
async function show(node: React.ReactNode): Promise<HTMLElement> {
  const el = document.createElement('div')
  document.body.append(el)
  host = el
  await act(async () => {
    root = createRoot(el)
    root.render(node)
  })
  return el
}
afterEach(async () => {
  await act(async () => root?.unmount())
  root = undefined
  host?.remove()
})

const text = (el: Element | null | undefined) => el?.textContent ?? ''

const rowIds = (page: HTMLElement) =>
  [...page.querySelectorAll('[data-overview-row]')].map((r) => r.getAttribute('data-overview-row'))
const pressed = (page: HTMLElement) =>
  [...page.querySelectorAll('[data-overview-controls] button[aria-pressed="true"]')].map(text)

describe('merged overview', () => {
  it('TestMergedNoCompanyBlocks', async () => {
    // covers: A1
    const page = await show(<TierView tiers={withOverview} market="us" />)
    expect(page.querySelector('[data-overview-groups]')).not.toBeNull()
    expect(page.querySelector('[data-company-block]')).toBeNull()
    expect(page.querySelector('[data-heads-companies]')).toBeNull()
    expect(page.querySelector('[data-col-head]')).toBeNull()
  })

  it.each(['fits', 'all'] as const)('TestMergedDefaultTier %s', async (tier) => {
    // covers: A2
    const tiers = structuredClone(withOverview)
    tiers.overview!.default_tier = tier
    const page = await show(<TierView tiers={tiers} market="us" />)
    expect(rowIds(page)).toEqual(tier === 'fits' ? ['r1'] : ['r2', 'r1', 'r3'])
    expect(pressed(page)).toEqual(['ov 范围内 3', tier === 'fits' ? 'ov 适合' : 'ov 不限', 'ov 按年化'])
  })

  it('TestMergedPickRevealsGroup', async () => {
    // covers: A6
    const tiers = structuredClone(withOverview)
    tiers.overview!.default_tier = 'fits'
    // CCC has one contract in range, to be looked at; none fits.
    const ccc = tiers.overview!.groups[1]!
    ccc.rows[0] = { ...ccc.rows[0]!, in_range: true, out_reason: null }
    const page = await show(<TierView tiers={tiers} market="us" />)
    expect(page.querySelector('[data-overview-group="CCC"]')).toBeNull()
    const link = [...page.querySelectorAll<HTMLElement>('[data-overview-companies] a')].find((a) => text(a) === 'CCC')!
    await act(async () => link.click())
    expect(page.querySelector('[data-overview-group="CCC"] [data-overview-row="y1"]')).not.toBeNull()
  })

  it('TestMergedRowExpandsDetails', async () => {
    // covers: A3
    const tiers = structuredClone(withOverview)
    // r1 has details in the tiers; r2 is there without fields; r3 is not there at all.
    const rows = tiers.tiers[0]!.rows
    const badge = tiers.badge_defs.push({ code: 'm-badge', label: 'm 徽标', gloss: 'm 说明', tone: 'warn' }) - 1
    const note = tiers.badge_defs.push({ code: 'm-note', label: 'm 备注', gloss: 'm 说明', tone: 'none' }) - 1
    const field = tiers.field_defs.push({ id: 'm-iv', label: 'm IV', hint: null }) - 1
    rows.push({ id: 'r1', badges: [badge], notes: [note], fields: [[field, 'm 57.3%']] }, { id: 'r2' })
    const page = await show(<TierView tiers={tiers} market="us" />)
    const arrow = (id: string) => page.querySelector<HTMLButtonElement>(`[data-overview-row="${id}"] button`)
    expect(arrow('r2')).toBeNull()
    expect(arrow('r3')).toBeNull()
    expect(arrow('r1')!.getAttribute('aria-expanded')).toBe('false')
    expect(text(page)).not.toContain('m 57.3%')
    await act(async () => arrow('r1')!.click())
    expect(arrow('r1')!.getAttribute('aria-expanded')).toBe('true')
    const below = page.querySelector('[data-overview-row="r1"]')!.nextElementSibling
    for (const want of ['m 徽标', 'm 备注', 'm IV', 'm 57.3%']) expect(text(below)).toContain(want)
    await act(async () => arrow('r1')!.click())
    expect(arrow('r1')!.getAttribute('aria-expanded')).toBe('false')
    expect(text(page)).not.toContain('m 57.3%')
  })

  it('TestMergedRecaptureButtons', async () => {
    // covers: A4
    const posted: string[][] = []
    const post = async (market: string, symbol: string) => void posted.push([market, symbol])
    const view = (running: boolean) => (
      <RecaptureProvider
        states={running ? [{ market: 'jp', symbol: 'CCC', state: 'running', keys_done: 2, keys_total: 9 }] : []}
        post={post}
        refetch={() => {}}
      >
        <TierView tiers={withOverview} market="jp" />
      </RecaptureProvider>
    )
    const page = await show(view(false))
    const inCompanies = (key: string) =>
      page.querySelector<HTMLButtonElement>(`[data-overview-companies] [data-recapture="jp:${key}"]`)!
    const inHead = () => page.querySelector<HTMLButtonElement>('[data-overview-head] [data-recapture="jp:AAA"]')!
    // CCC has no contract on the page; it is still re-captured from its company line.
    await act(async () => inCompanies('CCC').click())
    await act(async () => inHead().click())
    expect(posted).toEqual([
      ['jp', 'CCC'],
      ['jp', 'AAA'],
    ])
    await act(async () => root!.render(view(true)))
    expect(inCompanies('CCC').disabled).toBe(true)
    expect(text(page.querySelector('[data-overview-companies] [data-recapture-progress="jp:CCC"]'))).toContain('2/9')
  })

  it('TestMergedHeadFactsAndReason', async () => {
    // covers: A5
    const tiers = structuredClone(withOverview)
    Object.assign(tiers.overview!.companies[0]!, {
      spot_stale: true,
      spot_note: 'm 收盘价',
      quote_at: 'm 12-23 16:00',
      hidden_text: 'm 已隐藏 41 个',
      all_url: '/candidates?company=AAA',
      stock_url: '/stock/AAA',
      reason: null,
    })
    Object.assign(tiers.overview!.companies[1]!, { reason: 'm 有合约能卖，但都不在范围内。', stock_url: null })
    const page = await show(<TierView tiers={tiers} market="us" />)
    const head = page.querySelector('[data-overview-group="AAA"] [data-overview-head]')!
    expect(text(head)).toContain('现价已过时')
    const hint = [...head.querySelectorAll('[data-hint]')].find((el) => text(el).includes('ov $96.50'))
    expect(hint?.getAttribute('data-hint')).toContain('m 收盘价')
    // The quote time is on the head itself now (R-optdesk-396), not in the hint.
    expect(hint?.getAttribute('data-hint')).not.toContain('期权报价')
    const links = [...head.querySelectorAll('a')].map((a) => [text(a), a.getAttribute('href')])
    expect(links).toEqual([
      ['AAA', '/stock/AAA'],
      ['m 已隐藏 41 个', '/candidates?company=AAA'],
    ])
    const verdicts = [...page.querySelectorAll('[data-overview-companies] tbody tr td:nth-child(2)')].map(text)
    expect(verdicts).toEqual(['✓ ov 有可卖', '! ov 暂无可卖m 有合约能卖，但都不在范围内。'])
  })
})
