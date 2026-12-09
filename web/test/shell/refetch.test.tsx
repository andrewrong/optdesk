// covers: A6
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useRefetchedPayload } from '@/shell/refetch'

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
afterEach(async () => {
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
})
