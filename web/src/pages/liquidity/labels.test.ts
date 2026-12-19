import { expect, it } from 'vitest'
import { labelBox, placeLabels, type Box } from './chartLayout'

const hit = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
const area: Box = { x: 56, y: 28, w: 700, h: 150 }

it('labels do not overlap: markers on nearby dots and a reference label each get their own place', () => {
  // covers: A4
  const items = [
    { text: '利差窗口内最高 32 bp（2025-10-31）', x: 300, y: 60 },
    { text: '利差最新 3 bp（2026-12-16）', x: 700, y: 100 },
    { text: '利差窗口内最低 -15 bp（2026-05-20）', x: 330, y: 70 },
    { text: '利差窗口内次高 30 bp', x: 320, y: 64 },
  ]
  const ref: Box = { x: 60, y: 90, w: 200, h: 14 }
  const boxes = placeLabels(items, [ref], area).map((p, i) => labelBox(items[i]!.text, p!))
  for (const [i, b] of boxes.entries()) {
    expect(hit(b, ref), `label ${i} over the reference label`).toBe(false)
    for (const [j, c] of boxes.entries()) if (j > i) expect(hit(b, c), `labels ${i} and ${j}`).toBe(false)
    expect(b.x).toBeGreaterThanOrEqual(area.x)
    expect(b.x + b.w).toBeLessThanOrEqual(area.x + area.w)
    expect(b.y).toBeGreaterThanOrEqual(area.y)
    expect(b.y + b.h).toBeLessThanOrEqual(area.y + area.h)
  }
})

it('marker avoids data: a label with no free place near its dot gets none, one with a free place keeps it clear of the data', () => {
  // covers: A1
  const item = { text: '最新 3 bp', x: 300, y: 100 }
  const wall: Box = { x: 56, y: 28, w: 700, h: 150 }
  expect(placeLabels([item], [wall], area)).toEqual([null])
  const strip: Box = { x: 200, y: 80, w: 200, h: 16 } // a line through the dot's row
  const [spot] = placeLabels([item], [strip], area)
  expect(spot).not.toBeNull()
  expect(hit(labelBox(item.text, spot!), strip)).toBe(false)
})
