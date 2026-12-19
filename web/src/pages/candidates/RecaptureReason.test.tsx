// covers: A1
// A failed re-capture request shows what the owner does next: 403 asks to log in (link to /owner-login), 409/422/503
// and a network error each have their own Chinese reason.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RecaptureButton, RecaptureProvider } from '@/pages/candidates/Recapture'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let root: Root | null = null
afterEach(async () => {
  await act(async () => root?.unmount())
  root = null
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
})

async function clickWith(fetchImpl: () => Promise<Response>): Promise<HTMLElement> {
  vi.stubGlobal('fetch', vi.fn(fetchImpl))
  const host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(
      <RecaptureProvider states={[]} refetch={() => {}}>
        <RecaptureButton market="us" symbol="AAPL" />
      </RecaptureProvider>,
    )
  })
  await act(async () => {
    host.querySelector<HTMLButtonElement>('button[data-recapture]')!.click()
  })
  return host.querySelector<HTMLElement>('[data-recapture-reason]')!
}

const status = (code: number) => () => Promise.resolve(new Response('', { status: code }))

describe('recapture failure reasons', () => {
  it('403 asks to log in and links to /owner-login', async () => {
    const el = await clickWith(status(403))
    expect(el.textContent).toContain('登录')
    expect(el.querySelector('a')?.getAttribute('href')).toBe('/owner-login')
  })

  it('409 withdrawing', async () => {
    // covers: A1
    const el = await clickWith(status(409))
    expect(el.textContent).toBe('上一个重抓请求正在撤回，请稍后再试')
  })

  it.each([409, 422, 503])('%i has its own reason', async (code) => {
    const el = await clickWith(status(code))
    expect(el.textContent).not.toBe('提交失败，请稍后再试')
    expect(el.querySelector('a')).toBeNull()
    expect(el.textContent).not.toBe('')
  })

  it('the reasons differ from each other and from the network one', async () => {
    const seen = new Set<string>()
    for (const f of [status(409), status(422), status(503), () => Promise.reject(new TypeError('x'))]) {
      const el = await clickWith(f)
      seen.add(el.textContent ?? '')
      await act(async () => root?.unmount())
      document.body.innerHTML = ''
    }
    expect(seen.size).toBe(4)
    expect(seen.has('提交失败，请稍后再试')).toBe(false)
  })
})
