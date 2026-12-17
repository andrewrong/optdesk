// covers: A4 — the fold title of the not-passed table shows the total and the reasons of other_summary.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it } from 'vitest'
import { CandidateGroup } from '@/pages/candidates/CandidateGroup'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
let root: Root | undefined
afterEach(async () => {
  await act(async () => root?.unmount())
  document.body.innerHTML = ''
})

const cell = (text: string) => ({ text, value: null, badges: [], tone: 'none' })
const other = {
  columns: [{ id: 'company', label: 'Company', align: 'left', hint: null }],
  rows: [{ id: 'r1', cells: { company: cell('ACME') }, reasons: [] }],
}
const base = {
  kind: 'short_put', title: 'Short put', day: '2026-11-09', stale: false,
  counts: { ok: 0, blocked: 1203, unknown: 0 }, main: null, other, gap: null,
}

async function show(group: unknown) {
  const host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<CandidateGroup group={group as never} staleText={null} />)
  })
  return host
}

it('shows the total and the reason counts in the fold title', async () => {
  const host = await show({
    ...base,
    other_summary: { total: 1203, reasons: [{ code: 'wide_spread', text: '买卖价差过宽', count: 1000 }, { code: 'no_bid', text: '没有买价', count: 203 }], note: '其余见个股页' },
  })
  const t = host.querySelector('[data-other] button')?.textContent ?? ''
  expect(t).toContain('1203')
  expect(t).toContain('买卖价差过宽 1000')
  expect(t).toContain('没有买价 203')
})

it('keeps the old title when other_summary is absent', async () => {
  const host = await show(base)
  expect(host.querySelector('[data-other] button')?.textContent).toBe('Not passed / unconfirmed (1)')
})
