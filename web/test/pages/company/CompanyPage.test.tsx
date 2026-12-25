// What the reader of /company sees of page.company_page.v1. The payloads are the contract fixtures.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { CompanyPage } from '@/pages/company/CompanyPage'
import { TopNav } from '@/shell/TopNav'
import type { Payload } from '@/types/company_page'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const fixture = (name: string): Payload =>
  JSON.parse(readFileSync(path.resolve(import.meta.dirname, `../../../../contracts/fixtures/page.company_page.v1.${name}.json`), 'utf8'))

let root: Root | null = null
let host: HTMLElement | null = null
async function mount(node: ReactNode) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host as HTMLElement)
    root.render(node)
  })
  return host
}
const render = (payload: Payload) => mount(<CompanyPage payload={payload} />)
afterEach(async () => {
  await act(async () => root?.unmount())
  root = null
  host?.remove()
})

// The payload fields a reader reads; keys, paths, widths and tones are not text.
const textKeys = new Set(
  ('title price_text text sentence reason label value note name count_text summary footnote ' +
    'contract mark premium yield below zone range revenue_text income_text lines columns notes').split(' '),
)
function texts(value: unknown, key = ''): string[] {
  if (typeof value === 'string') return textKeys.has(key) && value !== '' ? [value] : []
  if (Array.isArray(value)) return value.flatMap((v) => texts(v, key))
  if (value === null || typeof value !== 'object') return []
  return Object.entries(value).flatMap(([k, v]) => (k === 'company' ? [] : texts(v, k)))
}
const missing = (el: HTMLElement, p: Payload) => texts(p).filter((t) => !el.textContent?.includes(t))
const block = (el: HTMLElement, name: string) => el.querySelector(`[data-block="${name}"]`)
const names = ['summary', 'health', 'price', 'cash', 'quarters', 'position', 'puts', 'sources'] as const

describe('company page', () => {
  // covers: A1
  it('TestCompanyRendersEveryBlock', async () => {
    const p = fixture('ok')
    p.choices = [{ key: 'US:TSM', label: '台积电 TSM', path: '/company?c=US%3ATSM' }]
    p.gaps = [{ kind: 'gap', reason: '', text: '有一处缺口' }]
    p.puts!.rows[0]!.mark = '跨财报'
    p.position!.notes = ['日元账户没有算进去']
    const el = await render(p)
    expect([...el.querySelectorAll('[data-block]')].map((b) => b.getAttribute('data-block'))).toEqual([...names])
    expect(texts(p).length).toBeGreaterThan(100)
    expect(missing(el, p)).toEqual([])
  })

  // covers: A2
  it('TestHealthRowExpands', async () => {
    const el = await render(fixture('ok'))
    const row = (key: string) => el.querySelector(`[data-aspect="${key}"]`) as HTMLDetailsElement
    expect(row('valuation').open).toBe(true)
    expect(row('financial_health').open).toBe(false)
    await act(async () => row('financial_health').querySelector('summary')!.click())
    expect(row('financial_health').open).toBe(true)
    const states = [...row('financial_health').querySelectorAll('li b')].map((b) => b.textContent)
    expect(states).toEqual(['过', '过', '没过', '没数据'])
    expect(row('financial_health').querySelector('li:last-child b')?.className).toContain('text-muted-foreground')
  })

  // covers: A3
  it('TestCompanyShowsReasons', async () => {
    const p = fixture('gap')
    const el = await render(p)
    for (const name of ['health', 'price', 'cash', 'quarters', 'position', 'puts'] as const) {
      expect(block(el, name)?.querySelector('[data-reason]')?.textContent).toBe(p[name]!.reason)
    }
    expect(missing(el, { ...p, puts: { ...p.puts!, columns: [] } })).toEqual([])
  })

  // covers: A4
  it('TestCompanyOmitsAbsentBlock', async () => {
    for (const absent of names) {
      const el = await render({ ...fixture('ok'), [absent]: null })
      expect([...el.querySelectorAll('[data-block]')].map((b) => b.getAttribute('data-block'))).toEqual(
        names.filter((n) => n !== absent),
      )
      await act(async () => root?.unmount())
      el.remove()
    }
  })
})

describe('navigation', () => {
  // covers: A5
  it('TestNavHasCompanyPage', async () => {
    const el = await mount(<TopNav />)
    const trigger = [...el.querySelectorAll('nav > div > button')].find((b) => b.textContent === '公司') as HTMLElement
    await act(async () => {
      trigger.focus()
      trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
    })
    const first = document.querySelector('[role="menu"] a')
    expect([first?.textContent, first?.getAttribute('href')]).toEqual(['一家公司', '/company'])
  })
})
