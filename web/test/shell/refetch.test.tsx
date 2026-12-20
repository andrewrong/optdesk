// covers: A6
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { REFETCH_EVENT, useRefetchedPayload } from '@/shell/refetch'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

type Shown = { price: string; at: string; stale: boolean }
const html = (p: Shown) => `<html><body><script type="application/json" id="vm">${JSON.stringify(p)}</script></body></html>`

function Probe({ initial, fetchHtml }: { initial: Shown; fetchHtml: () => Promise<string> }) {
  const p = useRefetchedPayload(initial, fetchHtml) as Shown
  return (
    <p data-testid="out">
      {p.price} {p.at} {p.stale ? 'stale' : 'fresh'}
    </p>
  )
}

let root: Root | null = null
let box: HTMLElement
beforeEach(() => {
  vi.useFakeTimers()
  box = document.body.appendChild(document.createElement('div'))
})
const setVisibility = (state: 'visible' | 'hidden') => {
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state })
  document.dispatchEvent(new Event('visibilitychange'))
}
const initial: Shown = { price: '$100.00', at: '15:00', stale: false }
const mount = async (fetchHtml: () => Promise<string>) => {
  await act(async () => {
    root = createRoot(box)
    root.render(<Probe initial={initial} fetchHtml={fetchHtml} />)
  })
}
const advance = (ms: number) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })

afterEach(async () => {
  setVisibility('visible')
  await act(async () => root?.unmount())
  root = null
  box.remove()
  vi.useRealTimers()
})

describe('open page refetch', () => {
  it('refetches after 60 seconds and renders the new price, time and stale mark', async () => {
    const fetchHtml = vi.fn(async () => html({ price: '$90.00', at: '15:01', stale: true }))
    await act(async () => {
      root = createRoot(box)
      root.render(<Probe initial={{ price: '$100.00', at: '15:00', stale: false }} fetchHtml={fetchHtml} />)
    })
    expect(box.textContent).toBe('$100.00 15:00 fresh')
    await act(async () => {
      await vi.advanceTimersByTimeAsync(59_000)
    })
    expect(fetchHtml).not.toHaveBeenCalled()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1_000)
    })
    expect(fetchHtml).toHaveBeenCalledTimes(1)
    expect(box.textContent).toBe('$90.00 15:01 stale')
  })

  it('hidden page sends no timed refetch', async () => {
    // covers: A1
    const fetchHtml = vi.fn(async () => html(initial))
    await mount(fetchHtml)
    setVisibility('hidden')
    await advance(300_000)
    expect(fetchHtml).not.toHaveBeenCalled()
  })

  it('visible again refetches only when stale', async () => {
    // covers: A2
    const fetchHtml = vi.fn(async () => html(initial))
    await mount(fetchHtml)
    setVisibility('hidden')
    await advance(61_000)
    expect(fetchHtml).not.toHaveBeenCalled()
    setVisibility('visible')
    await advance(0)
    expect(fetchHtml).toHaveBeenCalledTimes(1)
    setVisibility('hidden')
    await advance(30_000)
    setVisibility('visible')
    await advance(0)
    expect(fetchHtml).toHaveBeenCalledTimes(1)
  })

  it('refetch event works while hidden', async () => {
    // covers: A3
    const fetchHtml = vi.fn(async () => html(initial))
    await mount(fetchHtml)
    setVisibility('hidden')
    await act(async () => {
      window.dispatchEvent(new Event(REFETCH_EVENT))
    })
    expect(fetchHtml).toHaveBeenCalledTimes(1)
  })

  it('visible page refetches without overlap', async () => {
    // covers: A4
    let finish: (text: string) => void = () => {}
    const fetchHtml = vi.fn(() => new Promise<string>((resolve) => (finish = resolve)))
    await mount(fetchHtml)
    await advance(60_000)
    expect(fetchHtml).toHaveBeenCalledTimes(1)
    await advance(120_000)
    expect(fetchHtml).toHaveBeenCalledTimes(1)
    await act(async () => finish(html(initial)))
    await advance(60_000)
    expect(fetchHtml).toHaveBeenCalledTimes(2)
  })
})
