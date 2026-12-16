// Issues #1770, #1826: the list shows the groups and the rows in the order and with the strings Python sent; the fixtures are the
// independent reference.
import { readFileSync, readdirSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { StructuresList, validateStructuresList } from '@/pages/structure/StructuresList'
import { pages } from '@/shell/pages'
import { structuresStale } from './structuresPatches'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
const dir = path.resolve(import.meta.dirname, '../../../fixtures/structures-list')
const fixture = (name: string) => JSON.parse(readFileSync(path.join(dir, name), 'utf8'))
let root: Root | undefined
let host: HTMLElement
async function show(payload: unknown) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<StructuresList payload={payload as never} />)
  })
}
beforeEach(() => {
  vi.stubGlobal('matchMedia', () => ({ addEventListener: () => {}, removeEventListener: () => {} }))
})
afterEach(async () => {
  vi.unstubAllGlobals()
  await act(async () => root?.unmount())
  root = undefined
  host?.remove()
})

it('registers the page and validates the fixtures', () => {
  expect(pages.structures_list).toBeDefined()
  for (const name of readdirSync(dir).filter(
    (name) => name.endsWith('.json') && (!name.startsWith('bad-') || name === 'bad-version.json'),
  )) {
    expect(validateStructuresList(fixture(name)).ok, name).toBe(!name.startsWith('bad-'))
  }
  // stale.json is no longer a file: it is a patch over bad-version.json
  expect(validateStructuresList(structuresStale()).ok, 'stale').toBe(true)
})

type Cell = string | { text: string }
interface Row {
  symbol: string
  href: string
  kind_text: string
  expiry_text: string
  moneyness: Cell
  distance: Cell
  earned: Cell
  ex_dividend: Cell | null
  max_loss: { text: string }
  max_gain: { text: string }
  pnl: { text: string }
}
const shown = (cell: Cell) => (typeof cell === 'string' ? cell : cell.text)

it('shows the two groups in order, the rows in payload order, and each text as sent', async () => {
  const payload = fixture('ok.json')
  await show(payload)
  const cards = host.querySelectorAll('[data-structures-group]')
  expect([...cards].map((card) => card.getAttribute('data-structures-group'))).toEqual(
    payload.groups.map((group: { title: string }) => group.title),
  )
  expect(payload.groups.map((group: { title: string }) => group.title)).toEqual([
    'To decide this week',
    'Expires later',
  ])
  payload.groups.forEach((group: { rows: Row[] }, g: number) => {
    const trs = cards[g]!.querySelectorAll('tbody tr')
    expect(trs).toHaveLength(group.rows.length)
    group.rows.forEach((row, i) => {
      const tr = trs[i]!
      const link = tr.querySelector('td a')
      expect(link?.getAttribute('href')).toBe(row.href)
      expect(link?.textContent).toBe(row.symbol)
      const t = tr.textContent ?? ''
      for (const cell of [
        row.kind_text,
        row.expiry_text,
        shown(row.moneyness),
        shown(row.distance),
        shown(row.earned),
        row.max_loss.text,
        row.max_gain.text,
        row.pnl.text,
      ]) {
        expect(t).toContain(cell)
      }
    })
  })
})

it('shows the compare sentence of each row that has one, as sent', async () => {
  const payload = fixture('ok.json')
  payload.groups[0].rows[0].compare.sentence = 'Earned 12.3% (your target 50%), close cost $77.00'
  await show(payload)
  const first = host.querySelectorAll('[data-structures-group]')[0]!
  expect(first.textContent).toContain('Earned 12.3% (your target 50%), close cost $77.00')
  const sentences = [...host.querySelectorAll('[data-structures-compare]')].map((el) => el.textContent)
  expect(sentences).toEqual(
    payload.groups.flatMap((group: { rows: { compare?: { sentence: string } }[] }) =>
      group.rows.flatMap((row) => (row.compare ? [row.compare.sentence] : [])),
    ),
  )
})

it('shows In/out of the money and ex-dividend as badges from the payload text', async () => {
  const payload = fixture('ok.json')
  payload.groups[1].rows[0].ex_dividend = 'Ex-dividend 2026-11-18'
  await show(payload)
  const first = host.querySelectorAll('[data-structures-group]')[0]!.querySelector('tbody tr')!
  const badges = [...first.querySelectorAll('[data-slot="badge"]')].map((b) => b.textContent)
  expect(badges).toContain(payload.groups[0].rows[0].moneyness)
  const second = host.querySelectorAll('[data-structures-group]')[1]!.querySelector('tbody tr')!
  const flag = [...second.querySelectorAll('[data-slot="badge"]')].map((b) => b.textContent)
  expect(flag).toContain('Ex-dividend 2026-11-18')
})

it('shows a gap and the note once', async () => {
  const payload = fixture('gap.json')
  await show(payload)
  const all = host.textContent ?? ''
  expect(all.split(payload.note)).toHaveLength(2)
  const gaps = payload.groups
    .flatMap((group: { rows: Row[] }) => group.rows)
    .flatMap((row: Row) => [row.distance, row.earned])
    .filter((cell: Cell) => typeof cell !== 'string')
  expect(gaps.length).toBeGreaterThan(0)
  for (const gap of gaps) {
    expect(all).toContain(gap.text)
  }
})

const headerCell = (label: string) =>
  [...host.querySelectorAll('thead th')].find((th) => th.textContent?.includes(label))
const bodyCell = (label: string) => {
  const th = headerCell(label)!
  const index = [...th.parentElement!.children].indexOf(th)
  return host.querySelector('tbody tr')!.children[index]!
}

it('wide table wraps the text columns and not the figure columns', async () => {
  const payload = fixture('ok.json')
  payload.groups[1].rows[0].ex_dividend = 'Ex-dividend 2026-11-18'
  await show(payload)
  for (const label of ['类型', '价内/价外', '除息']) {
    expect(bodyCell(label).className, label).toContain('whitespace-normal')
  }
  for (const label of ['距现价', '已赚 %', '最大亏损', '最大盈利', '浮动盈亏']) {
    expect(bodyCell(label).className, label).not.toContain('whitespace-normal')
  }
})

it('ex-dividend column is hidden with a Chinese line when no row has one', async () => {
  await show(fixture('ok.json'))
  const line = '除息日列暂无数据：当前没有可用的除息日来源，已隐藏。'
  expect(headerCell('除息')).toBeUndefined()
  expect((host.textContent ?? '').split(line)).toHaveLength(2)
})

it('empty group shows a Chinese line and no table', async () => {
  const payload = fixture('ok.json')
  payload.groups[0].rows = []
  payload.groups[1].rows = []
  await show(payload)
  const cards = host.querySelectorAll('[data-structures-group]')
  expect(cards[0]!.querySelector('table')).toBeNull()
  expect(cards[1]!.querySelector('table')).toBeNull()
  expect(cards[0]!.textContent).toContain('本周没有需要决定的结构。')
  expect(cards[1]!.textContent).toContain('没有其他结构。')
})

// covers: A1
it('我的期权账户摘要与提示列: renders account summaries before the groups, and the account, days and hint columns', async () => {
  const payload = fixture('ok.json')
  payload.accounts = [
    { alias: 'mine', title: '我的账户', margin_text: '保证金占用 38%', act_count: 2, warn_count: 1, notices_href: '/options/notices' },
    { alias: 'wife', title: '太太账户', margin_text: null, act_count: 0, warn_count: 0, notices_href: '/options/notices?a=wife' },
  ]
  payload.links = [{ label: '盈亏', href: '/options/pnl' }]
  const row = payload.groups[0].rows[0]
  row.account = '我的账户'
  row.dte_text = '剩 3 天'
  row.hint_text = '临近到期，注意行权'
  await show(payload)
  const summaries = [...host.querySelectorAll('[data-structures-account]')]
  expect(summaries).toHaveLength(2)
  expect(summaries[0]!.textContent).toContain('我的账户')
  expect(summaries[0]!.textContent).toContain('保证金占用 38%')
  expect(summaries[0]!.textContent).toContain('2')
  expect(summaries[0]!.querySelector('a')?.getAttribute('href')).toBe('/options/notices')
  const firstGroup = host.querySelector('[data-structures-group]')!
  expect(summaries[0]!.compareDocumentPosition(firstGroup) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(bodyCell('账户').textContent).toBe('我的账户')
  expect(bodyCell('剩余天数').textContent).toBe('剩 3 天')
  expect(bodyCell('提示').textContent).toBe('临近到期，注意行权')
  const link = host.querySelector('[data-structures-links] a')
  expect(link?.getAttribute('href')).toBe('/options/pnl')
  expect(link?.textContent).toBe('盈亏')
})

it('我的期权无新字段时不变: no accounts, no links and no new columns', async () => {
  await show(fixture('ok.json'))
  expect(host.querySelector('[data-structures-account]')).toBeNull()
  expect(host.querySelector('[data-structures-links]')).toBeNull()
  expect(headerCell('账户')).toBeUndefined()
  expect(headerCell('剩余天数')).toBeUndefined()
  expect(headerCell('提示')).toBeUndefined()
})
