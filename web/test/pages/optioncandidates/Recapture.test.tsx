// covers: A5
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { RecaptureButton, RecaptureProvider, type RecaptureState } from '@/pages/candidates/Recapture'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let root: Root | undefined
let host: HTMLElement
beforeEach(() => vi.useFakeTimers())
afterEach(async () => {
  await act(async () => root?.unmount())
  root = undefined
  host?.remove()
  vi.useRealTimers()
})

type Props = { states: RecaptureState[]; post?: (m: string, s: string) => Promise<void>; refetch?: () => void }
async function show({ states, post = async () => {}, refetch = () => {} }: Props) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(
      <RecaptureProvider states={states} post={post} refetch={refetch}>
        <RecaptureButton market="us" symbol="AAPL" />
        <RecaptureButton market="us" symbol="" />
      </RecaptureProvider>,
    )
  })
  return host
}
const button = (symbol: string) => host.querySelector<HTMLButtonElement>(`[data-recapture="us:${symbol}"]`)!
const st = (over: Partial<RecaptureState>): RecaptureState => ({
  market: 'us',
  symbol: 'AAPL',
  state: 'running',
  keys_done: 0,
  keys_total: 1,
  ...over,
})

describe('re-capture buttons', () => {
  it('posts the market and the symbol of the clicked button', async () => {
    const post = vi.fn(async () => {})
    await show({ states: [], post })
    expect(button('AAPL').disabled).toBe(false)
    await act(async () => button('AAPL').click())
    await act(async () => button('').click())
    expect(post.mock.calls).toEqual([
      ['us', 'AAPL'],
      ['us', ''],
    ])
  })

  it('disables the button of a queued or running request and shows its progress', async () => {
    await show({ states: [st({ state: 'running', keys_done: 0, keys_total: 1 }), st({ symbol: '', state: 'queued', keys_done: 3, keys_total: 30 })] })
    expect(button('AAPL').disabled).toBe(true)
    expect(host.querySelector('[data-recapture-progress="us:AAPL"]')!.textContent).toContain('0/1')
    expect(button('').disabled).toBe(true)
    expect(host.querySelector('[data-recapture-progress="us:"]')!.textContent).toContain('3/30')
  })

  it('shows the Chinese reason of a refused request and keeps the button usable', async () => {
    await show({ states: [st({ state: 'refused', reason_text: '该市场当前闭市，没有重新抓取' })] })
    expect(button('AAPL').disabled).toBe(false)
    expect(host.querySelector('[data-recapture-reason="us:AAPL"]')!.textContent).toBe('该市场当前闭市，没有重新抓取')
    expect(host.querySelector('[data-recapture-progress="us:AAPL"]')).toBeNull()
  })

  it('refetches while a request is open and once more when it ends', async () => {
    const refetch = vi.fn()
    await show({ states: [st({ state: 'running' })], refetch })
    await act(async () => void vi.advanceTimersByTime(5000))
    expect(refetch).toHaveBeenCalledTimes(1)
    refetch.mockClear()
    await act(async () => {
      root!.render(
        <RecaptureProvider states={[st({ state: 'done', keys_done: 1 })]} post={async () => {}} refetch={refetch}>
          <RecaptureButton market="us" symbol="AAPL" />
        </RecaptureProvider>,
      )
    })
    expect(refetch).toHaveBeenCalledTimes(1)
    await act(async () => void vi.advanceTimersByTime(20000))
    expect(refetch).toHaveBeenCalledTimes(1)
  })
})

describe('whole-market button label', () => {
  // covers: A1
  it('names the market on each whole-market button and keeps 重抓 on a symbol button', async () => {
    host = document.createElement('div')
    document.body.append(host)
    await act(async () => {
      root = createRoot(host)
      root.render(
        <RecaptureProvider states={[]} post={async () => {}} refetch={() => {}}>
          <RecaptureButton market="us" symbol="" />
          <RecaptureButton market="jp" symbol="" />
          <RecaptureButton market="us" symbol="AAPL" />
        </RecaptureProvider>,
      )
    })
    expect(host.querySelector('[data-recapture="us:"]')!.textContent).toBe('重抓美股整个市场')
    expect(host.querySelector('[data-recapture="jp:"]')!.textContent).toBe('重抓日股整个市场')
    expect(host.querySelector('[data-recapture="us:AAPL"]')!.textContent).toBe('重抓')
  })
})
