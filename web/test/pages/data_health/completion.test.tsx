// The first screen of the data health page (R-optdesk-446): it prints the completion block of the payload, and its
// retry buttons post to the job console. The block is added to the contract fixture `ok`.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { registration } from '@/pages/data_health/DataHealthPage'
import type { Payload } from '@/types/data_health_page'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

type Completion = NonNullable<Payload['completion']>
type Category = Completion['categories'][number]
type Item = Category['open'][number]

const category = (key: Category['key'], name: string, over: Partial<Category> = {}): Category => ({
  key,
  name,
  total: 3,
  done: 3,
  level: 'ok',
  days: [{ day: '2026-12-23', level: 'warn' }, { day: '2026-12-24', level: 'ok' }],
  note: '都齐了',
  open: [],
  ...over,
})
const allDone = (): Completion => ({
  total: 18,
  done: 18,
  level: 'ok',
  headline: '今天的数据齐了',
  repeat_pulls: 0,
  updated: '12-26 11:00',
  categories: [
    category('prices', '股票与汇率'),
    category('options', '期权报价'),
    category('macro', '宏观'),
    category('filings', '财报、13F 与日历'),
    category('account', '账户'),
    category('compute', '计算'),
  ],
})
const item = (over: Partial<Item> = {}): Item => ({
  job: 'fred_series',
  subject: 'BAMLH0A0HYM2',
  day: '2026-12-24',
  name: '宏观序列 BAMLH0A0HYM2',
  count: 1,
  reason: '出错，等待重试',
  attempts: 1,
  next_try: '12-26 19:40',
  retryable: true,
  why_not: '',
  ...over,
})
// Two categories with open items: macro with one that can be retried, compute with another.
const unfinished = (): Completion => {
  const c = allDone()
  c.done = 16
  c.level = 'warn'
  c.headline = '有 2 项数据没齐'
  c.categories[2] = category('macro', '宏观', { done: 2, level: 'warn', note: '1 项没完成', open: [item()] })
  c.categories[5] = category('compute', '计算', {
    done: 2,
    level: 'warn',
    note: '1 项没完成',
    open: [item({ job: 'compute_figures', subject: 'US:AAA', name: '指标计算 US:AAA', reason: '等待拉取', attempts: 0 })],
  })
  return c
}

const payloadWith = (completion: Completion): Payload => {
  const p: Payload = JSON.parse(
    readFileSync(path.resolve(import.meta.dirname, '../../../../contracts/fixtures/page.data_health_page.v1.ok.json'), 'utf8'),
  )
  p.form = { post_path: '/owner-job-console', expires: '0', mac: 'm' }
  p.completion = completion
  return p
}

let root: Root | null = null
let host: HTMLElement
const View = registration.page.component as unknown as (props: { payload: Payload }) => React.ReactElement
async function show(payload: Payload) {
  await act(async () => root?.render(<View payload={payload} />))
}
async function render(payload: Payload) {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await show(payload)
  return host
}
afterEach(async () => {
  await act(async () => root?.unmount())
  root = null
  host.remove()
  vi.unstubAllGlobals()
})

const first = () => host.querySelector('[data-completion]') as HTMLElement
const rows = () => [...first().querySelectorAll<HTMLButtonElement>('button[data-category]')]
const buttons = (text: RegExp) => [...first().querySelectorAll('button')].filter((b) => text.test(b.textContent ?? ''))
const click = async (el: Element | undefined) => {
  expect(el).toBeDefined()
  await act(async () => (el as HTMLElement).click())
}
const openRow = (key: string) => click(rows().find((r) => r.dataset.category === key))

describe('data health first screen', () => {
  it('completion all done: one sentence, six rows and no retry button', async () => {
    // covers: A1
    await render(payloadWith(allDone()))
    expect(host.querySelector('h1')?.textContent).toBe('今天的数据齐了')
    expect(rows().map((r) => r.querySelector('strong')?.textContent)).toEqual([
      '股票与汇率', '期权报价', '宏观', '财报、13F 与日历', '账户', '计算',
    ])
    expect(rows()[0]?.textContent).toContain('3 / 3')
    expect(rows()[0]?.textContent).toContain('都齐了')
    expect([...(rows()[0]?.querySelectorAll('[data-day]') ?? [])].map((d) => d.getAttribute('data-level'))).toEqual(['warn', 'ok'])
    expect(buttons(/重试|再试/)).toEqual([])
    expect(first().querySelector('table')).toBeNull()
  })
})

describe('data health categories', () => {
  it('completion lists open items only: a clicked category shows its unfinished items', async () => {
    // covers: A2
    await render(payloadWith(unfinished()))
    expect(first().querySelector('tbody')).toBeNull()
    await openRow('macro')
    expect(rows()[2]?.getAttribute('aria-expanded')).toBe('true')
    const listed = [...first().querySelectorAll('tbody tr')].map((tr) =>
      [...tr.querySelectorAll('td')].slice(0, 4).map((td) => td.textContent),
    )
    expect(listed).toEqual([['宏观序列 BAMLH0A0HYM2', '出错，等待重试', '1 次', '12-26 19:40']])
    await openRow('prices')
    expect(rows()[0]?.getAttribute('aria-expanded')).toBe('true')
    expect(first().textContent).toContain('这一类没有没完成的项')
    await openRow('macro')
    expect(first().querySelector('tbody')).toBeNull()
  })
})

type Posted = { url: string; method: string | undefined; body: Record<string, string> }
// The job console answers 303, which a fetch that does not follow it sees as an opaque redirect.
const redirected = () => ({ ok: false, status: 0, type: 'opaqueredirect', text: async () => '' }) as unknown as Response
function stubPost(answer: () => Response | Promise<Response> = redirected) {
  const posted: Posted[] = []
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    posted.push({ url, method: init?.method, body: Object.fromEntries(new URLSearchParams(String(init?.body))) })
    return answer()
  })
  return posted
}

describe('data health retry', () => {
  it('completion retry one: posts the item and the button says queued', async () => {
    // covers: A3
    const posted = stubPost()
    let refetches = 0
    const count = () => void refetches++
    window.addEventListener('optdesk:refetch', count)
    await render(payloadWith(unfinished()))
    await openRow('macro')
    await click(buttons(/^现在再试$/)[0])
    window.removeEventListener('optdesk:refetch', count)
    expect(posted).toEqual([
      {
        url: '/owner-job-console',
        method: 'POST',
        body: { action: 'retry', job: 'fred_series', subject: 'BAMLH0A0HYM2', day: '2026-12-24', expires: '0', mac: 'm' },
      },
    ])
    const button = buttons(/已排队/)[0] as HTMLButtonElement
    expect(button.textContent).toBe('已排队')
    expect(button.disabled).toBe(true)
    expect(refetches).toBe(1)
    // The next payload still lists the item while it waits for its run: the button stays queued.
    await show(payloadWith(unfinished()))
    expect(buttons(/已排队/).some((b) => b.textContent === '已排队')).toBe(true)
    // It ran and failed again: it can be asked once more.
    const failed = unfinished()
    failed.categories[2]!.open = [item({ attempts: 2 })]
    await show(payloadWith(failed))
    expect(buttons(/^现在再试$/)).toHaveLength(1)
  })
})

describe('data health retry all', () => {
  it('completion retry all: one post, and the button cannot be pressed again', async () => {
    // covers: A4
    const posted = stubPost()
    await render(payloadWith(unfinished()))
    const all = buttons(/全部重试/)[0] as HTMLButtonElement
    expect(all?.textContent).toBe('全部重试（2 项）')
    await click(all)
    expect(posted.map((p) => p.body)).toEqual([{ action: 'retry_all', expires: '0', mac: 'm' }])
    expect(all.disabled).toBe(true)
    expect(all.textContent).toBe('已排队，拉完自动更新')
    await click(all)
    expect(posted).toHaveLength(1)
    await openRow('macro')
    const one = buttons(/已排队$/)
    expect(one.length).toBeGreaterThan(0)
    expect(buttons(/现在再试/)).toEqual([])
  })
})

describe('data health no retry', () => {
  it('completion not retryable: shows the reason and no button', async () => {
    // covers: A5
    const c = unfinished()
    c.categories[2]!.open = [item({ retryable: false, why_not: '来源断线，恢复后才能重试' })]
    c.categories[5]!.open = []
    await render(payloadWith(c))
    expect(buttons(/全部重试/)).toEqual([])
    await openRow('macro')
    expect(first().querySelector('tbody')?.textContent).toContain('来源断线，恢复后才能重试')
    expect(first().querySelectorAll('tbody button')).toHaveLength(0)
  })
})

const refused = (status: number, body: string) => () =>
  ({ ok: false, status, type: 'basic', text: async () => body }) as unknown as Response

describe('data health retry refusals', () => {
  it.each([
    ['not logged in', refused(403, 'forbidden\n'), '没有登录口令'],
    ['refused', refused(409, '<!doctype html><body><p>这一项已经有值，不用重拉</p><p><a href="/job-console">Back</a></p></body>'), '这一项已经有值，不用重拉'],
    ['server error', refused(500, 'internal error'), '提交失败（HTTP 500）'],
    ['no network', () => Promise.reject(new TypeError('Failed to fetch')), '连不上服务'],
  ])('completion retry failed: %s', async (_name, answer, reason) => {
    // covers: A6
    stubPost(answer)
    await render(payloadWith(unfinished()))
    await openRow('macro')
    await click(buttons(/^现在再试$/)[0])
    const cell = first().querySelector('tbody tr td:last-child') as HTMLElement
    expect(cell.querySelector('[role="alert"]')?.textContent).toContain(reason)
    expect(cell.querySelector('button')?.textContent).toBe('现在再试')
    expect(cell.querySelector('button')?.disabled).toBe(false)

    const all = buttons(/全部重试/)[0] as HTMLButtonElement
    await click(all)
    expect(all.disabled).toBe(false)
    expect(all.textContent).toBe('全部重试（2 项）')
    expect(first().querySelector('header [role="alert"]')?.textContent).toContain(reason)
  })
})

describe('data health times', () => {
  it('shows owner-zone times without UTC', async () => {
    // covers: A4
    const p = payloadWith(unfinished())
    // The build time stays an instant in the payload; the page prints the words the payload gives.
    p.built_at = '2026-12-26T03:00:00Z'
    await render(p)
    await openRow('macro')
    expect(first().querySelector('header')?.textContent).toContain('更新于 12-26 11:00')
    expect(first().querySelector('tbody td[data-l="下次"]')?.textContent).toBe('12-26 19:40')
    expect(first().textContent).not.toContain('UTC')
  })
})

describe('data health records', () => {
  it('keeps the earlier blocks folded under the first screen', async () => {
    await render(payloadWith(allDone()))
    const records = host.querySelector('details[data-records]') as HTMLDetailsElement
    expect(records.open).toBe(false)
    expect(records.querySelector('summary')?.textContent).toBe('详细记录')
    expect(records.querySelector('[data-legend]')).not.toBeNull()
  })

  it('shows the earlier page when the payload has no completion block', async () => {
    const p = payloadWith(allDone())
    delete p.completion
    await render(p)
    expect(host.querySelector('[data-completion]')).toBeNull()
    expect(host.querySelector('details')).toBeNull()
    expect(host.querySelector('h1')?.textContent).toBe('数据健康')
  })
})
