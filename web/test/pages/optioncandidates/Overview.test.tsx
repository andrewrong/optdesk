// The overview of the tier view (R-optdesk-374): the company table and the contracts grouped by company, drawn above
// the company blocks. The page only shows, hides and orders by what the payload says.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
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

describe('overview', () => {
  it('TestOverviewCompaniesTable', async () => {
    // covers: A1
    const page = await show(<TierView tiers={withOverview} market="us" />)
    const section = page.querySelector('[data-overview-companies]')!
    expect(section).not.toBeNull()
    expect(text(section)).toContain('ov 公司一览')
    expect(text(section)).toContain('ov 一览说明')
    expect([...section.querySelectorAll('thead th')].map(text)).toEqual(
      withOverview.overview!.texts.company_columns.map((c) => c.label),
    )
    const rows = [...section.querySelectorAll('tbody tr')]
    expect(rows.map((r) => [...r.querySelectorAll('td')].map(text))).toEqual([
      ['AAA', '✓ ov 有可卖', 'ov $96.50', 'ov $90.00ov 手填', 'ov 高 7%', 'ov 01-28', 'ov 87.5%', 'f3', 'c1', 'w2', 'g4'],
      ['CCC', '! ov 暂无可卖', 'ov $50.00', '·', '·', 'ov 未知', '·', 'f0', 'c1', 'w0', 'g0'],
    ])
    // The ticker links to the group of that company, which is on the page.
    const href = rows[0]!.querySelector('a')!.getAttribute('href')!
    expect(href.startsWith('#')).toBe(true)
    expect(page.querySelector(`[id="${href.slice(1)}"]`)?.getAttribute('data-overview-group')).toBe('AAA')
    // Above the company blocks.
    const block = page.querySelector('[data-company-block]')!
    expect(section.compareDocumentPosition(block) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })
})

const group = (page: HTMLElement, key: string) => page.querySelector(`[data-overview-group="${key}"]`)
const groupKeys = (page: HTMLElement) =>
  [...page.querySelectorAll('[data-overview-group]')].map((g) => g.getAttribute('data-overview-group'))
const rowIds = (page: HTMLElement, key: string) =>
  [...(group(page, key)?.querySelectorAll('[data-overview-row]') ?? [])].map((r) => r.getAttribute('data-overview-row'))
const cells = (page: HTMLElement, id: string) =>
  [...page.querySelectorAll(`[data-overview-row="${id}"] td`)].map(text)

describe('overview groups', () => {
  it('TestOverviewGroupsDefaultInRange', async () => {
    // covers: A2
    const two = structuredClone(withOverview)
    two.overview!.groups[1]!.rows.push({ ...two.overview!.groups[1]!.rows[0]!, id: 'y2', in_range: true, out_reason: null })
    two.overview!.groups[1]!.orders.yield = ['y2', 'y1']
    two.overview!.groups.reverse()
    const page = await show(<TierView tiers={two} market="us" />)
    expect(groupKeys(page)).toEqual(['CCC', 'AAA'])
    expect(rowIds(page, 'AAA')).toEqual(['r2', 'r1', 'r3'])
    expect(rowIds(page, 'CCC')).toEqual(['y2'])
    const head = text(group(page, 'AAA')!.querySelector('[data-overview-head]'))
    for (const want of [
      'AAA', 'ov 有可卖', 'gl spot ov $96.50', 'gl buy_price ov $90.00', 'ov 手填', 'ov 高 7%', 'gl next_earnings ov 01-28',
      'gl best_yield ov 87.5%', 'gl fits f3', 'gl check c1', 'gl wide w2', 'gl grey g4',
    ]) {
      expect(head).toContain(want)
    }
    const section = page.querySelector('[data-overview-groups]')!
    expect(text(section)).toContain('ov 全部合约')
    expect(text(section)).toContain('ov 合约说明')
    expect([...section.querySelectorAll('thead th')].map(text)).toEqual(withOverview.overview!.texts.columns.map((c) => c.label))
    expect(cells(page, 'r2')).toEqual([
      '! ov 待查', 'ov $88', '01-15 ov 23 天ov 到期前财报', 'ov margin r2ov margin sub r2', 'ov below r2',
      'ov premium r2', 'ov yield r2', '',
    ])
    expect(cells(page, 'r1')[2]).toBe('01-15 ov 23 天')
    const block = page.querySelector('[data-company-block]')!
    expect(section.compareDocumentPosition(block) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })
})

// click presses the control of the overview with this text.
async function click(page: HTMLElement, label: string) {
  const button = [...page.querySelectorAll('[data-overview-controls] button')].find((b) => text(b) === label)
  if (!button) throw new Error(`no control ${label}`)
  await act(async () => (button as HTMLElement).click())
}

describe('overview scope', () => {
  it('TestOverviewScopeAllShowsOutRows', async () => {
    // covers: A3
    const page = await show(<TierView tiers={withOverview} market="us" />)
    const controls = page.querySelector('[data-overview-controls]')!
    expect(text(controls)).toContain('ov 筛选范围：')
    expect(text(controls)).toContain('ov 到期 ov 23–38 天')
    expect(groupKeys(page)).toEqual(['AAA'])
    await click(page, 'ov 全部 5')
    expect(groupKeys(page)).toEqual(['AAA', 'CCC'])
    expect(rowIds(page, 'AAA')).toEqual(['r2', 'r1', 'r3', 'x1'])
    expect(rowIds(page, 'CCC')).toEqual(['y1'])
    const out = page.querySelector('[data-overview-row="x1"]')!
    expect(out.getAttribute('data-out-of-range')).toBe('true')
    expect(out.className).toContain('text-muted-foreground')
    expect(cells(page, 'x1')[0]).toBe('ov 范围外')
    expect(cells(page, 'x1')[7]).toBe('ov Delta 不在范围')
    expect(page.querySelector('[data-overview-row="r1"]')!.hasAttribute('data-out-of-range')).toBe(false)
    await click(page, 'ov 范围内 3')
    expect(rowIds(page, 'AAA')).toEqual(['r2', 'r1', 'r3'])
  })
})

describe('overview company links', () => {
  // follow clicks the ticker of a company and returns the group its link points at, if the page then has it.
  async function follow(page: HTMLElement, ticker: string) {
    const link = [...page.querySelectorAll<HTMLElement>('[data-overview-companies] a')].find((a) => text(a) === ticker)!
    await act(async () => link.click())
    const id = link.getAttribute('href')!.slice(1)
    expect(window.location.hash).toBe(`#${id}`)
    return page.querySelector(`[id="${id}"]`)?.getAttribute('data-overview-group')
  }
  const pressed = (page: HTMLElement) =>
    [...page.querySelectorAll('[data-overview-controls] button[aria-pressed="true"]')].map(text)

  it('TestOverviewCompaniesTableLinksHiddenGroup', async () => {
    // covers: A1
    const page = await show(<TierView tiers={withOverview} market="us" />)
    // A group on the page: the choice stays.
    await click(page, 'ov 适合')
    expect(await follow(page, 'AAA')).toBe('AAA')
    expect(pressed(page)).toEqual(['ov 范围内 3', 'ov 适合', 'ov 按年化'])
    await click(page, 'ov 不限')
    // CCC has no row in range: the scope opens to all.
    expect(group(page, 'CCC')).toBeNull()
    expect(await follow(page, 'CCC')).toBe('CCC')
    expect(pressed(page)).toEqual(['ov 全部 5', 'ov 不限', 'ov 按年化'])
    // Filters that hide every row of the company are cleared, the order stays.
    await click(page, 'ov 适合')
    await click(page, 'ov 排除财报')
    await click(page, 'ov 按边际')
    expect(group(page, 'CCC')).toBeNull()
    expect(await follow(page, 'CCC')).toBe('CCC')
    expect(pressed(page)).toEqual(['ov 全部 5', 'ov 不限', 'ov 按边际'])
  })
})

describe('overview company without contracts', () => {
  it('TestOverviewCompaniesTableNoLinkWithoutRows', async () => {
    // covers: A1
    const empty = structuredClone(withOverview)
    empty.overview!.groups[1] = { key: 'CCC', rows: [], orders: { yield: [], margin: [], below_spot: [] } }
    const page = await show(<TierView tiers={empty} market="us" />)
    const tickers = [...page.querySelectorAll('[data-overview-companies] tbody tr td:first-child')]
    expect(tickers.map((cell) => [text(cell), cell.querySelector('a') !== null])).toEqual([
      ['AAA', true],
      ['CCC', false],
    ])
  })
})

describe('overview filters', () => {
  it('TestOverviewFiltersHideRowsAndEmptyGroups', async () => {
    // covers: A4
    const page = await show(<TierView tiers={withOverview} market="us" />)
    await click(page, 'ov 全部 5')

    await click(page, 'ov 适合')
    expect(groupKeys(page)).toEqual(['AAA'])
    expect(rowIds(page, 'AAA')).toEqual(['r1', 'x1'])
    await click(page, 'ov 待查')
    expect(rowIds(page, 'AAA')).toEqual(['r2'])
    expect(rowIds(page, 'CCC')).toEqual(['y1'])
    await click(page, 'ov 价差宽')
    expect(groupKeys(page)).toEqual(['AAA'])
    expect(rowIds(page, 'AAA')).toEqual(['r3'])
    await click(page, 'ov 不限')

    await click(page, 'ov 只看低于')
    expect(groupKeys(page)).toEqual(['AAA'])
    expect(rowIds(page, 'AAA')).toEqual(['r1', 'r3'])
    await click(page, 'ov 排除财报')
    expect(rowIds(page, 'AAA')).toEqual(['r1'])
    await click(page, 'ov 只看低于')
    expect(rowIds(page, 'AAA')).toEqual(['r1', 'x1'])
    expect(rowIds(page, 'CCC')).toEqual(['y1'])
    await click(page, 'ov 排除财报')
    expect(rowIds(page, 'AAA')).toEqual(['r2', 'r1', 'r3', 'x1'])
  })
})

describe('overview sort', () => {
  it('TestOverviewSortUsesPayloadOrder', async () => {
    // covers: A5
    const page = await show(<TierView tiers={withOverview} market="us" />)
    expect(text(page.querySelector('[data-overview-controls]'))).toContain('ov 组内排序')
    await click(page, 'ov 按边际')
    expect(rowIds(page, 'AAA')).toEqual(['r3', 'r2', 'r1'])
    await click(page, 'ov 按距现价')
    expect(rowIds(page, 'AAA')).toEqual(['r1', 'r3', 'r2'])
    await click(page, 'ov 全部 5')
    expect(rowIds(page, 'AAA')).toEqual(['r1', 'r3', 'r2', 'x1'])
    await click(page, 'ov 按年化')
    expect(rowIds(page, 'AAA')).toEqual(['r2', 'r1', 'r3', 'x1'])
  })
})

describe('overview absent', () => {
  it('TestOverviewAbsentKeepsBlocks', async () => {
    const without = structuredClone(withOverview)
    delete without.overview
    const page = await show(<TierView tiers={without} market="us" />)
    expect(page.querySelector('[data-overview-companies]')).toBeNull()
    expect(page.querySelector('[data-overview-groups]')).toBeNull()
    expect([...page.querySelectorAll('[data-company-block]')].map((b) => b.getAttribute('data-company-block'))).toEqual([
      'AAA',
      'BBB',
      'CCC',
      'DDD',
    ])
  })
})
