import { expect, it } from 'vitest'
import { spanDomain } from './chartLayout'

const none = { markers: [], ref_lines: [], bands: [] }

it('zero floor: a stack_area of non-negative data starts its axis at 0', () => {
  // covers: A2
  const [lo, hi] = spanDomain({ ...none, markers: [{ value: 29195 }] }, 'stack_area')([20000, 29300])
  expect(lo).toBe(0)
  expect(hi).toBeGreaterThanOrEqual(29300)
})
