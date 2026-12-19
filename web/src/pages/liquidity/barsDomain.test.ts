import { expect, it } from 'vitest'
import { barsTicks, spanDomain } from './chartLayout'

it('bars domain: holds 0 and the data, markers and reference lines, within 1.4 times their range', () => {
  // covers: A3
  const w = {
    markers: [{ value: -1234 }],
    ref_lines: [{ value: 1126 }, { value: -1126 }],
    bands: [],
  }
  const [lo, hi] = spanDomain(w, 'bars')([-1300, 800])
  expect(lo).toBeLessThanOrEqual(-1300)
  expect(hi).toBeGreaterThanOrEqual(1126)
  expect(hi - lo).toBeLessThanOrEqual((1126 + 1300) * 1.4)
  expect(lo).toBeLessThanOrEqual(0)
  expect(hi).toBeGreaterThanOrEqual(0)
})

it('bars domain: all-positive bars still reach 0', () => {
  // covers: A3
  const [lo, hi] = spanDomain({ markers: [], ref_lines: [], bands: [] }, 'bars')([200, 900])
  expect(lo).toBeLessThanOrEqual(0)
  expect(hi - lo).toBeLessThanOrEqual(900 * 1.4)
})

it('bars domain: ends are round numbers', () => {
  // covers: A3
  const w = { markers: [], ref_lines: [], bands: [] }
  const [lo, hi] = spanDomain(w, 'bars')([-3500, 4700])
  expect(lo % 1000 === 0).toBe(true)
  expect(hi % 1000 === 0).toBe(true)
  expect(hi - lo).toBeLessThanOrEqual(8200 * 1.4)
})

it('bars domain: ticks are multiples of one step and include 0', () => {
  // covers: A3
  const w = { markers: [], ref_lines: [], bands: [] }
  const ticks = barsTicks(w, [-3900, 4700])
  const [lo, hi] = spanDomain(w, 'bars')([-3900, 4700])
  expect(ticks).toContain(0)
  expect(ticks.length).toBeGreaterThanOrEqual(3)
  expect(ticks.length).toBeLessThanOrEqual(7)
  const step = ticks[1]! - ticks[0]!
  expect(ticks.every((t, i) => i === 0 || Math.abs(t - ticks[i - 1]! - step) < 1e-9)).toBe(true)
  expect(ticks.every((t) => t >= lo && t <= hi)).toBe(true)
  expect(ticks.every((t) => Math.abs(t / step - Math.round(t / step)) < 1e-9)).toBe(true)
})
