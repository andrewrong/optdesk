// covers: A6
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ScanProgressBars, type ScanProgress } from '@/pages/candidates/ScanProgress'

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

const entry = (over: Partial<ScanProgress>): ScanProgress => ({
  market: 'us',
  planned: 200,
  captured: 50,
  percent: 25,
  state: 'scanning',
  missing: 0,
  ...over,
})
async function show(entries: ScanProgress[], refetch: () => void) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<ScanProgressBars entries={entries} refetch={refetch} />)
  })
}
async function rerender(entries: ScanProgress[], refetch: () => void) {
  await act(async () => root!.render(<ScanProgressBars entries={entries} refetch={refetch} />))
}
const text = (market: string) => host.querySelector(`[data-scan-progress="${market}"]`)?.textContent ?? ''

describe('scan progress bars', () => {
  it('shows captured/planned, percent and the state of each market', async () => {
    await show([entry({}), entry({ market: 'jp', planned: 40, captured: 37, percent: 92, state: 'ended', missing: 3 })], () => {})
    expect(text('us')).toContain('50/200')
    expect(text('us')).toContain('25%')
    expect(text('us')).toContain('扫描中')
    expect(text('jp')).toContain('37/40')
    expect(text('jp')).toContain('已结束，缺 3 只')
  })

  it('says 正常 for health ok, 需要看一下 for check, and neither without health', async () => {
    const ended = { state: 'ended' as const, planned: 40, captured: 40, percent: 100 }
    await show(
      [entry({ ...ended, health: 'ok' }), entry({ ...ended, market: 'jp', health: 'check' }), entry({})],
      () => {},
    )
    const rows = host.querySelectorAll('[data-scan-progress]')
    expect(rows[0]?.textContent).toContain('正常')
    expect(rows[0]?.textContent).not.toContain('需要看一下')
    expect(rows[1]?.textContent).toContain('需要看一下')
    expect(rows[1]?.textContent).not.toContain('正常')
    expect(rows[2]?.textContent).not.toMatch(/正常|需要看一下/)
  })

  it('shows nothing without entries', async () => {
    await show([], () => {})
    expect(host.querySelector('[data-scan-progress]')).toBeNull()
  })

  it('refetches every 5 seconds while scanning, renders the new count, and once more when it ends', async () => {
    const refetch = vi.fn()
    await show([entry({})], refetch)
    await act(async () => void vi.advanceTimersByTime(5000))
    expect(refetch).toHaveBeenCalledTimes(1)
    await act(async () => void vi.advanceTimersByTime(5000))
    expect(refetch).toHaveBeenCalledTimes(2)
    await rerender([entry({ captured: 120, percent: 60 })], refetch)
    expect(text('us')).toContain('120/200')
    refetch.mockClear()
    await rerender([entry({ captured: 190, percent: 95, state: 'ended', missing: 10 })], refetch)
    expect(refetch).toHaveBeenCalledTimes(1)
    await act(async () => void vi.advanceTimersByTime(20000))
    expect(refetch).toHaveBeenCalledTimes(1)
  })
})
