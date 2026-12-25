// The company page prints the payload as sent. The payloads are the contract fixtures.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { CompanyPage, registration } from '@/pages/company/CompanyPage'
import { validate, type Payload } from '@/types/company_page'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const fixture = (name: string): Payload =>
  JSON.parse(readFileSync(path.resolve(import.meta.dirname, `../../../../contracts/fixtures/page.company_page.v1.${name}.json`), 'utf8'))

let root: Root | null = null
let host: HTMLElement | null = null
async function render(payload: Payload) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host as HTMLElement)
    root.render(<CompanyPage payload={payload} />)
  })
  return host
}
afterEach(async () => {
  await act(async () => root?.unmount())
  host?.remove()
})
const blocks = (el: HTMLElement) => [...el.querySelectorAll('[data-block]')].map((b) => b.getAttribute('data-block'))

describe('company page', () => {
  it('shows the blocks in the order of the design', async () => {
    const p = fixture('ok')
    expect(validate(p).ok).toBe(true)
    const el = await render(p)
    expect(registration.schema).toBe('company_page')
    expect(blocks(el)).toEqual(['summary', 'health', 'price', 'cash', 'quarters', 'position', 'puts', 'sources'])
    expect(el.querySelector('[data-conclusion]')?.textContent).toContain('要再跌 20% 到 113 才进区')
    expect(el.querySelectorAll('[data-aspect]')).toHaveLength(5)
    expect(el.querySelectorAll('[data-quarter]')).toHaveLength(6)
    expect((el.querySelector('[data-zone="buy"]') as HTMLElement).style.left).toBe('12.3%')
  })

  it('prints the family shares and the puts as sent', async () => {
    const el = await render(fixture('ok'))
    const shares = [...el.querySelectorAll('[data-share]')].map((b) => b.querySelector('b')?.textContent)
    expect(shares).toEqual(['7%', '12%'])
    expect((el.querySelector('[data-share="assigned"] .bg-primary\\/50') as HTMLElement).style.width).toBe('25%')
    const rows = [...el.querySelectorAll('[data-put]')].map((r) => r.getAttribute('data-put'))
    expect(rows).toEqual(['110 · 1-29', '127 · 1-15', '125 · 1-29'])
    expect(el.querySelector('[data-block="puts"] a')?.getAttribute('href')).toBe('/options/candidates?company=7')
  })

  it('writes the reason of a block without data', async () => {
    const p = fixture('gap')
    expect(validate(p).ok).toBe(true)
    const el = await render(p)
    expect(el.querySelector('[data-block="health"] [data-reason]')?.textContent).toContain('日本公司')
    expect(el.querySelectorAll('[data-aspect]')).toHaveLength(0)
  })

  it('refuses a field the contract does not name', () => {
    expect(validate({ ...fixture('ok'), extra: 1 }).ok).toBe(false)
  })
})
