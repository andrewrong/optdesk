// The stress block of household_risk: every string is a field of the payload; a payload without it renders as before.
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import type { HouseholdRisk } from '../../../src/generated/household_risk.v1'
import { HouseholdRiskView } from '@/pages/risk/view'
import { ok } from './fixtures/ok'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let root: Root | null = null
async function show(payload: HouseholdRisk) {
  const host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<HouseholdRiskView payload={payload} />)
  })
  return host
}
afterEach(async () => {
  await act(async () => root?.unmount())
  root = null
  document.body.innerHTML = ''
})

const stress: NonNullable<HouseholdRisk['stress']> = {
  title: 'STRESS-TITLE',
  meaning: 'STRESS-MEANING',
  range_text: 'STRESS-RANGE',
  heads: ['h-name', 'h-loss', 'h-move', 'h-cash', 'h-ratio', 'h-day'],
  rows: [
    {
      name: 'main',
      data_day: '2026-01-05',
      worst_loss: { value: 1200, text: 'LOSS-1200' },
      move_text: 'MOVE-20',
      assignment_cash: { value: 30000, text: 'CASH-30000' },
      excess_ratio_text: 'RATIO-20',
      ladder: [{ move_text: 'LADDER-MOVE', pnl_text: 'LADDER-PNL', assignment_cash_text: 'LADDER-CASH' }],
    },
  ],
  notes: ['STRESS-NOTE'],
  gap: null,
}

describe('stress block', () => {
  // covers: A4
  it('shows the rows, ladder points and notes as sent', async () => {
    const host = await show({ ...ok, stress } as HouseholdRisk)
    const block = host.querySelector('[data-block="stress"]')
    expect(block).not.toBeNull()
    const text = block?.textContent ?? ''
    for (const s of [...Object.values(stress.heads), 'STRESS-TITLE', 'STRESS-MEANING', 'STRESS-RANGE', 'main', 'LOSS-1200',
      'MOVE-20', 'CASH-30000', 'RATIO-20', '2026-01-05', 'LADDER-MOVE', 'LADDER-PNL', 'LADDER-CASH', 'STRESS-NOTE']) {
      expect(text).toContain(s)
    }
  })

  // covers: A4
  it('shows the gap text instead of rows', async () => {
    const gapped = { ...stress, rows: [], gap: { reason: 'no_data', text: 'STRESS-GAP' } }
    const host = await show({ ...ok, stress: gapped } as HouseholdRisk)
    expect(host.querySelector('[data-block="stress"] [data-gap]')?.textContent).toContain('STRESS-GAP')
  })

  // covers: A4
  it('leaves the page unchanged when the field is absent', async () => {
    const host = await show(ok as HouseholdRisk)
    expect(host.querySelector('[data-block="stress"]')).toBeNull()
  })
})
