// The today page prints the payload as sent, block by block. The payload is the render fixture.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { registration, TodayPage } from '@/pages/today/TodayPage'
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
    expect(el.querySelectorAll('[data-trend] [title]')).toHaveLength(12 * 12)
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
