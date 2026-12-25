import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { requestRefetch, useRefetchedPayload } from '@/shell/refetch'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let root: Root | null = null
afterEach(async () => {
  await act(async () => root?.unmount())
  root = null
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const page = (n: number, etag?: string) => () =>
  new Response(`<script type="application/json" id="vm">{"n":${n}}</script>`, {
    headers: etag ? { ETag: etag } : {},
  })
const notModified = () => new Response(null, { status: 304 })

// open shows a page with {"n":0} whose refetches get the answers in turn.
async function open(...answers: (() => Response)[]) {
  const sent: (string | null)[] = []
  const responses: Response[] = []
  vi.stubGlobal('fetch', async (_url: string, init?: RequestInit) => {
    sent.push(new Headers(init?.headers).get('If-None-Match'))
    const response = answers[sent.length - 1]!()
    vi.spyOn(response, 'text')
    responses.push(response)
    return response
  })
  const shown = { payload: undefined as unknown }
  const Probe = () => {
    shown.payload = useRefetchedPayload({ n: 0 })
    return null
  }
  await act(async () => {
    root = createRoot(document.createElement('div'))
    root.render(createElement(Probe))
  })
  const refetch = () =>
    act(async () => {
      requestRefetch()
      await new Promise((done) => setTimeout(done, 0))
    })
  return { sent, responses, shown, refetch }
}

describe('page refetch', () => {
  // covers: A6
  it('sends If-None-Match with the ETag of the last answer', async () => {
    const p = await open(page(1, 'W/"a"'), page(2, 'W/"b"'), page(3), page(4))
    for (let i = 0; i < 4; i++) await p.refetch()
    expect(p.sent).toEqual([null, 'W/"a"', 'W/"b"', null])
    expect(p.shown.payload).toEqual({ n: 4 })
  })

  // covers: A5
  it('keeps the shown content on a 304 and reads no body', async () => {
    const warn = vi.spyOn(console, 'warn')
    const p = await open(page(1, 'W/"a"'), notModified, notModified)
    await p.refetch()
    const before = p.shown.payload
    await p.refetch()
    await p.refetch()
    expect(p.shown.payload).toBe(before)
    expect(p.responses[1]!.text).not.toHaveBeenCalled()
    expect(p.sent).toEqual([null, 'W/"a"', 'W/"a"'])
    expect(warn).not.toHaveBeenCalled()
  })
})
