// The dot of the data state at the right of the navigation bar (R-optdesk-446), read from /data-health/level.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TopNav } from '@/shell/TopNav'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let root: Root | null = null
let host: HTMLElement
async function show(answer: () => Promise<Response>) {
  const asked: string[] = []
  vi.stubGlobal('fetch', async (url: string) => {
    asked.push(url)
    return answer()
  })
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<TopNav />)
  })
  return asked
}
afterEach(async () => {
  await act(async () => root?.unmount())
  root = null
  host.remove()
  vi.unstubAllGlobals()
})

const level = (value: string) => async () =>
  ({ ok: true, status: 200, json: async () => ({ level: value }) }) as unknown as Response

describe('navigation', () => {
  it.each([
    ['ok', level('ok'), '数据正常', 'bg-success'],
    ['warn', level('warn'), '有数据在重试', 'bg-warn-fill'],
    ['down', level('down'), '有数据要你处理', 'bg-down'],
    ['unknown', async () => ({ ok: false, status: 404 }) as Response, '数据状态读不到', 'bg-muted-foreground'],
    ['unknown', () => Promise.reject(new TypeError('Failed to fetch')), '数据状态读不到', 'bg-muted-foreground'],
    ['unknown', level('purple'), '数据状态读不到', 'bg-muted-foreground'],
  ])('status dot %s', async (state, answer, label, colour) => {
    // covers: A7
    const asked = await show(answer)
    expect(asked).toEqual(['/data-health/level'])
    const link = host.querySelector('a[data-level]')
    expect(link?.getAttribute('data-level')).toBe(state)
    expect(link?.getAttribute('href')).toBe('/data-health')
    expect(link?.getAttribute('aria-label')).toBe(label)
    expect(link?.querySelector('span')?.classList.contains(colour)).toBe(true)
  })
})
