// The option-open block of the data health page prints the producer's rows as given and is absent without them.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import * as pageFolder from '@/pages/data_health/DataHealthPage'
import type { Payload } from '@/types/data_health_page'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const base: Payload = JSON.parse(
  readFileSync(path.resolve(import.meta.dirname, '../../../../contracts/fixtures/page.data_health_page.v1.ok.json'), 'utf8'),
)

const withBlock: Payload = {
  ...base,
  option_open: {
    title: '今日期权开盘运行 Today\'s option-open runs',
    day: '2026-11-12',
    notes: ['Option chains stored today: US 1 names, 10 contracts; index no run yet; gaps: none.'],
    rows: [
      {
        dataset: 'plan.option_open_item',
        key: 'preopen',
        market: 'us',
        status: 'failed',
        error_code: 'E_PLAN',
        reason_code: 'no_chain',
        returned_n: 4,
        usable_n: 0,
        detail: 'AAPL: outside the range',
      },
      {
        dataset: 'ops.not_wired',
        key: 'option_open_plan',
        market: 'us',
        status: 'not_wired',
        error_code: null,
        reason_code: 'not_wired',
        returned_n: 0,
        usable_n: 0,
        detail: 'OT_PG_DSN_OPTION_OPEN',
      },
    ],
  },
}

let root: Root | null = null
let host: HTMLElement | null = null
async function render(payload: Payload) {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  const View = pageFolder.registration.page.component as unknown as (props: { payload: Payload }) => React.ReactElement
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host as HTMLElement)
    root.render(<View payload={payload} />)
  })
  return host
}
afterEach(async () => {
  await act(async () => root?.unmount())
  host?.remove()
  vi.unstubAllGlobals()
})

describe('option open block', () => {
  it('prints the title, the note and every row as given', async () => {
    const el = await render(withBlock)
    const text = el.querySelector('[data-option-open]')?.textContent ?? ''
    const block = withBlock.option_open!
    expect(text).toContain(block.title)
    expect(text).toContain(block.notes[0])
    for (const r of block.rows) {
      expect(text).toContain(r.key)
      expect(text).toContain(r.detail ?? '')
    }
    expect(text).toContain('not_wired')
  })

  it('is absent when the payload has no block', async () => {
    const el = await render(base)
    expect(el.querySelector('[data-option-open]')).toBeNull()
  })
})
