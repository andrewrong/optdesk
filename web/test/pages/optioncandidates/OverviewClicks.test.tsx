// Clicking on the overview (R-optdesk-397): a company line goes to its contract group, a contract line opens its
// details.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TierView } from '@/pages/candidates/TierView'
import type { TierView as Tiers } from '@/generated/option_candidates_page.v2'
import { withOverview } from './fixtures/overview'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
let root: Root | undefined
let host: HTMLElement | undefined
async function show(tiers: Tiers): Promise<HTMLElement> {
  const el = document.createElement('div')
  document.body.append(el)
  host = el
  await act(async () => {
    root = createRoot(el)
    root.render(<TierView tiers={tiers} market="us" />)
  })
  return el
}
afterEach(async () => {
  await act(async () => root?.unmount())
  root = undefined
  host?.remove()
  window.getSelection()?.removeAllRanges()
  window.history.replaceState(null, '', window.location.pathname)
  vi.useRealTimers()
})

// jsdom follows a link one task after the click.
const click = (el: Element) =>
  act(async () => {
    el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }))
    if (vi.isFakeTimers()) await vi.advanceTimersByTimeAsync(0)
  })
const companyLine = (page: HTMLElement, ticker: string) =>
  [...page.querySelectorAll('[data-overview-companies] tbody tr')].find((tr) => tr.querySelector('td')?.textContent === ticker)!
const head = (page: HTMLElement, key: string) => page.querySelector(`[data-overview-group="${key}"] [data-overview-head]`)

describe('overview clicks', () => {
  it('TestCompanyRowJumps', async () => {
    // covers: A1
    vi.useFakeTimers()
    const tiers = structuredClone(withOverview)
    const ccc = tiers.overview!.groups[1]!
    ccc.rows[0] = { ...ccc.rows[0]!, in_range: true, out_reason: null }
    const page = await show(tiers)
    const cells = [...companyLine(page, 'CCC').querySelectorAll('td')]
    // The last cell holds the re-capture button.
    await click(cells.at(-1)!.querySelector('button')!)
    expect(window.location.hash).toBe('')
    expect(head(page, 'CCC')!.hasAttribute('data-highlight')).toBe(false)
    // The buy price's source badge is a hint, not a way to the group.
    await click(companyLine(page, 'AAA').querySelector('[data-hint]')!)
    expect(window.location.hash).toBe('')
    for (const cell of cells.slice(0, -1)) {
      window.history.replaceState(null, '', window.location.pathname)
      await click(cell)
      expect(window.location.hash).toBe('#overview-us-CCC')
      expect(head(page, 'CCC')!.hasAttribute('data-highlight')).toBe(true)
      expect(head(page, 'AAA')!.hasAttribute('data-highlight')).toBe(false)
    }
    await act(async () => void vi.advanceTimersByTime(5000))
    expect(head(page, 'CCC')!.hasAttribute('data-highlight')).toBe(false)
  })

  it('TestRevealOnlyPickedCompany', async () => {
    // covers: A2
    const tiers = structuredClone(withOverview)
    // AAA has one out-of-range line behind the range; CCC has nothing but one.
    const page = await show(tiers)
    const rows = (key: string) => page.querySelectorAll(`[data-overview-group="${key}"] [data-overview-row]`).length
    const chip = (label: string) =>
      [...page.querySelectorAll('[data-overview-controls] button')].find((b) => b.textContent === label)!
    const link = (ticker: string) => companyLine(page, ticker).querySelector('a')!
    expect([rows('AAA'), rows('CCC')]).toEqual([3, 0])
    await click(link('CCC'))
    expect([rows('AAA'), rows('CCC')]).toEqual([3, 1])
    expect(head(page, 'CCC')!.textContent).toContain('已放宽显示这家')
    expect(head(page, 'AAA')!.textContent).not.toContain('已放宽')
    expect(chip('ov 范围内 3').getAttribute('aria-pressed')).toBe('true')
    // Taken back on the head of the group.
    await click([...head(page, 'CCC')!.querySelectorAll('button')].find((b) => b.textContent === '收回')!)
    expect([rows('AAA'), rows('CCC')]).toEqual([3, 0])
    // A change of the filters ends it too.
    await click(link('CCC'))
    await click(chip('ov 待查'))
    expect([rows('AAA'), rows('CCC')]).toEqual([1, 0])
  })

  // AAA's line r1 with details.
  const withDetails = () => {
    const tiers = structuredClone(withOverview)
    const field = tiers.field_defs.push({ id: 'm-iv', label: 'm IV', hint: null }) - 1
    tiers.tiers[0]!.rows.push({ id: 'r1', fields: [[field, 'm 57.3%']] })
    tiers.overview!.companies[0]!.stock_url = '/stock/AAA'
    return tiers
  }
  const line = (page: HTMLElement, id: string) => page.querySelector(`[data-overview-row="${id}"]`)!
  const detail = (page: HTMLElement) => page.querySelector('[data-overview-detail="r1"]')

  it('TestContractRowTogglesDetails', async () => {
    // covers: A3
    const page = await show(withDetails())
    const cells = [...line(page, 'r1').querySelectorAll('td')]
    for (const cell of cells) {
      await click(cell)
      expect(detail(page)).not.toBeNull()
      await click(cell)
      expect(detail(page)).toBeNull()
    }
    const arrow = line(page, 'r1').querySelector('button')!
    await click(arrow)
    expect(detail(page)).not.toBeNull()
    await click(arrow)
    expect(detail(page)).toBeNull()
    // Selecting text is not a click on the line.
    window.getSelection()!.selectAllChildren(cells[1]!)
    await click(cells[1]!)
    expect(detail(page)).toBeNull()
  })

  it('TestDetailsLinkToStock', async () => {
    // covers: A4
    const page = await show(withDetails())
    await click(line(page, 'r1'))
    const link = detail(page)!.querySelector('a')
    expect([link?.textContent, link?.getAttribute('href')]).toEqual(['看这只股票的全部期权', '/stock/AAA'])
  })
})
