// The today page prints the payload as sent, block by block. The payload is the render fixture.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { registration, TodayPage } from '@/pages/today/TodayPage'
import { TopNav } from '@/shell/TopNav'
import { validate, type Payload } from '@/types/today_page'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const fixture = (): Payload =>
  JSON.parse(readFileSync(path.resolve(import.meta.dirname, '../../../fixtures/today-page/ok.json'), 'utf8'))

let root: Root | null = null
let host: HTMLElement | null = null
async function render(payload: Payload) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host as HTMLElement)
    root.render(<TodayPage payload={payload} />)
  })
  return host
}
afterEach(async () => {
  await act(async () => root?.unmount())
  host?.remove()
})

describe('today page', () => {
  it('shows the blocks in the order of the design', async () => {
    const p = fixture()
    expect(validate(p).ok).toBe(true)
    const el = await render(p)
    expect(registration.schema).toBe('today_page')
    expect([...el.querySelectorAll('[data-block]')].map((b) => b.getAttribute('data-block'))).toEqual([
      'summary', 'environment', 'sectors', 'trend', 'changes', 'nearest', 'account', 'coming', 'data',
    ])
    expect([...el.querySelectorAll('h2')].map((h) => h.textContent)).toEqual(['宏观', '公司', '我的账户', '接下来'])
    expect(el.querySelectorAll('[data-environment]')).toHaveLength(5)
    expect(el.querySelectorAll('[data-trend] [aria-label]')).toHaveLength(12 * 12)
    expect(el.querySelector('a[href="/company?c=nvidia"]')?.textContent).toContain('营收同比多 103%')
    expect((el.querySelector('[data-near="tsm"] [data-bar]') as HTMLElement).style.width).toBe('24%')
  })

  it('says why a block has no data and keeps the others', async () => {
    const p = fixture()
    p.account = { ...p.account, sentence: '', reason: '这一块的数据读取失败。', items: [] }
    const el = await render(p)
    expect(el.querySelector('[data-block="account"] [data-reason]')?.textContent).toBe('这一块的数据读取失败。')
    expect(el.querySelectorAll('[data-environment]')).toHaveLength(5)
  })

  it('refuses a field the contract does not name', () => {
    expect(validate({ ...fixture(), extra: 1 }).ok).toBe(false)
  })
})

// Strings that are data for the view, not text it prints. Cell titles are read on the cell (TestSectorTrendCellLabel).
const notText = new Set(['schema', 'run_id', 'built_at', 'key', 'tone', 'effect', 'band', 'path', 'width', 'cells'])
const texts = (v: unknown): string[] => {
  if (typeof v === 'string') return v === '' ? [] : [v]
  if (typeof v !== 'object' || v === null) return []
  return Object.entries(v).flatMap(([k, x]) => (notText.has(k) ? [] : texts(x)))
}

describe('today page acceptance', () => {
  it('TestTodayRendersEveryBlock: prints every block and every text of the payload', async () => {
    const p = fixture()
    const el = await render(p)
    expect(el.querySelectorAll('[data-block]')).toHaveLength(9)
    const shown = el.textContent ?? ''
    expect(texts(p).filter((t) => !shown.includes(t))).toEqual([])
  })

  it('TestSectorTrendGrid: twelve cells, the conclusion and the near four weeks for each sector', async () => {
    const el = await render(fixture())
    const rows = [...el.querySelectorAll('[data-trend-row]')]
    expect(rows).toHaveLength(12)
    expect(rows.map((r) => r.querySelectorAll('[data-cell]').length)).toEqual(Array(12).fill(12))
    expect(rows[0]?.textContent).toContain('科技')
    expect(rows[0]?.textContent).toContain('由弱转强')
    expect(rows[0]?.textContent).toContain('+2.9')
  })

  it('TestTodayCompanyLink: each company row leads to its company', async () => {
    const el = await render(fixture())
    const links = [...el.querySelectorAll('[data-block="changes"] li > a')]
    expect(links).toHaveLength(5)
    const nvidia = links.find((a) => a.textContent?.includes('英伟达'))
    expect(nvidia?.getAttribute('href')).toBe('/company?c=nvidia')
  })

  it('TestTodayShowsReasons: a block with only a reason says it', async () => {
    const p = fixture()
    p.macro.trend = { ...p.macro.trend, sentence: '', reason: '这一块没有数据。', heads: [], rows: [], footnote: '' }
    p.company.nearest = { ...p.company.nearest, sentence: '', reason: '这一块的数据读取失败。', rows: [], footnote: '' }
    const el = await render(p)
    expect(el.querySelector('[data-block="trend"] [data-reason]')?.textContent).toBe('这一块没有数据。')
    expect(el.querySelector('[data-block="nearest"] [data-reason]')?.textContent).toBe('这一块的数据读取失败。')
    expect(el.querySelector('[data-trend]')).toBeNull()
  })
})

describe('today page trend cells', () => {
  const cells = (el: Element) => [...el.querySelectorAll<HTMLElement>('[data-trend-row] [data-cell]')]

  // covers: A3
  it('TestSectorTrendCellLabel: a focused or hovered cell shows its week and figure', async () => {
    const el = await render(fixture())
    const [first, second] = cells(el)
    expect(el.querySelector('[role="tooltip"]')).toBeNull()
    expect(first?.getAttribute('aria-label')).toBe('10-09 当周 -1.7')
    await act(async () => first?.focus())
    expect([...el.querySelectorAll('[role="tooltip"]')].map((t) => t.textContent)).toEqual(['10-09 当周 -1.7'])
    await act(async () => first?.blur())
    expect(el.querySelector('[role="tooltip"]')).toBeNull()
    await act(async () => second?.dispatchEvent(new MouseEvent('mouseover', { bubbles: true })))
    expect(el.querySelector('[role="tooltip"]')?.textContent).toBe('10-16 当周 -5.7')
    await act(async () => second?.dispatchEvent(new MouseEvent('mouseout', { bubbles: true })))
    expect(el.querySelector('[role="tooltip"]')).toBeNull()
  })
})

describe('today page items', () => {
  it('TestTodayItemLink: each item to handle leads to its page', async () => {
    const el = await render(fixture())
    const links = [...el.querySelectorAll('[data-block="account"] li > a')]
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['/household', '/household'])
    expect(links[0]?.textContent).toContain('微软 460 put')
  })

  // covers: A7
  it('TestTodayItemAction: what to do about an item is a block of its own, and none when empty', async () => {
    const p = fixture()
    const [first, second] = p.account.items
    Object.assign(first ?? {}, { detail: '现价只高出行权价 1.4%。', action: '想接股票就不动；不想接就移仓。' })
    Object.assign(second ?? {}, { action: '' })
    expect(validate(p).ok).toBe(true)
    const el = await render(p)
    const [one, two] = [...el.querySelectorAll('[data-block="account"] li > a')]
    expect(one?.querySelector(':scope > [data-action]')?.textContent).toBe('想接股票就不动；不想接就移仓。')
    expect(two?.querySelector('[data-action]')).toBeNull()
    expect(two?.children).toHaveLength(2)
  })
})

describe('today page navigation', () => {
  // covers: A6
  it('TestNavHasToday: the bar links to /today right after 首页', async () => {
    window.history.pushState({}, '', '/today')
    host = document.createElement('div')
    document.body.append(host)
    await act(async () => {
      root = createRoot(host as HTMLElement)
      root.render(<TopNav />)
    })
    const bar = [...host.querySelectorAll('nav > div > *')]
    expect(bar.slice(0, 2).map((e) => [e.textContent, e.getAttribute('href')])).toEqual([
      ['首页', '/home'],
      ['今天', '/today'],
    ])
    expect(bar[1]?.getAttribute('aria-current')).toBe('page')
  })
})
