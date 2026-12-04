// covers: A6
// The home envelope's top-level stale_after drives a freshness banner: shown once the clock is past it, absent before.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { HomePage } from '@/pages/home/HomePage'
import { ok } from '../../../test/pages/home/home-v2/fixtures/ok'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

// jsdom has no ResizeObserver, which the Radix slider measures with. Set once, never unstubbed: files may share the global.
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

let root: Root | null = null
let host: HTMLElement

async function renderAt(now: string) {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(now))
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<HomePage payload={ok} />)
  })
}

beforeEach(() => {
  root = null
})
afterEach(async () => {
  await act(async () => root?.unmount())
  host.remove()
  vi.useRealTimers()
})

describe('HomePage freshness banner', () => {
  it('renders the banner when now is after the top-level stale_after', async () => {
    await renderAt(new Date(Date.parse(ok.stale_after) + 60_000).toISOString())
    expect(host.querySelector('[data-home-stale-banner] [data-stale="true"]')).not.toBeNull()
  })
  it('renders no banner before stale_after', async () => {
    await renderAt(new Date(Date.parse(ok.stale_after) - 60_000).toISOString())
    expect(host.querySelector('[data-home-stale-banner]')).toBeNull()
  })
})
