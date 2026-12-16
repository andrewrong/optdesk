// The home "today" card: act items first, before the overview card; absent when the payload has no today.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { HomePage } from '@/pages/home/HomePage'
import type { Payload } from '@/types/home_page'
import { ok } from '../../../test/pages/home/home-v2/fixtures/ok'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

if (!('ResizeObserver' in globalThis)) {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
}

const today = {
  title: '今天要处理',
  items: [
    { severity: 'warn', title: '即将到期', text: 'WDC 12-18 到期', href: '/options/notices#warn' },
    { severity: 'act', title: '现金不足', text: '缺 $19,031.61', href: '/options/notices#act' },
  ],
  decide: { title: '本周待决策', rows: [{ href: '/options/structures#a', text: '结构 A' }] },
  data_line: { href: '/data/gaps', text: '数据缺口 2 项' },
} as unknown as NonNullable<Payload['today']>

let root: Root | null = null
let host: HTMLElement

async function render(payload: Payload) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<HomePage payload={payload} />)
  })
}

afterEach(async () => {
  await act(async () => root?.unmount())
  host.remove()
})

describe('HomePage today card', () => {
  it('renders act before warn, links from the payload, before the overview card', async () => {
    // covers: A1
    await render({ ...ok, today } as unknown as Payload)
    const card = host.querySelector('[data-home-today]')
    expect(card).not.toBeNull()
    expect(card?.textContent).toContain('今天要处理')
    const links = [...(card?.querySelectorAll('[data-today-item] a') ?? [])]
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['/options/notices#act', '/options/notices#warn'])
    expect(card?.querySelector('[data-today-item][data-severity="act"] [data-slot="alert"]')?.className).toContain(
      'text-destructive',
    )
    const overview = host.querySelector('[data-card="overview"]')
    expect(overview).not.toBeNull()
    expect(card?.compareDocumentPosition(overview as Element) ?? 0).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
    expect(card?.querySelector('a[href="/data/gaps"]')).not.toBeNull()
    expect(card?.querySelector('a[href="/options/structures#a"]')).not.toBeNull()
  })
  it('renders no today card without today', async () => {
    // covers: A2
    await render(ok as unknown as Payload)
    expect(host.querySelector('[data-home-today]')).toBeNull()
  })
})
