// The three rows reuse the two existing styles of the block: lines for the summary sentence, taps for the folded rows.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it } from 'vitest'
import { LiquidityBlock } from '@/pages/macro/LiquidityBlock'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
const v4 = (name: string) =>
  JSON.parse(
    readFileSync(
      path.resolve(import.meta.dirname, `../../../../contracts/fixtures/page.macro_page.v4.${name}.json`),
      'utf8',
    ),
  )
type Row = { label: string; text: string; data_day: string | null }
type View = {
  key: string
  label: string
  text: string | { text: string }
  headline: string | null
  summary: string | null
  detail: string[]
  rows: Row[]
}
let root: Root | undefined
let host: HTMLElement
async function show(p: { liquidity_title: string; liquidity: unknown }) {
  host = document.createElement('div')
  document.body.append(host)
  await act(async () => {
    root = createRoot(host)
    root.render(<LiquidityBlock title={p.liquidity_title} liquidity={p.liquidity as never} />)
  })
}
afterEach(async () => {
  await act(async () => root?.unmount())
  root = undefined
  host?.remove()
})
const shape = (el: Element) => [...el.children].map((c) => `${c.tagName}.${c.className}`)

it('renders the summary sentence of each row with the structure of a liquidity line', async () => {
  // covers: A1
  const p = v4('golden')
  await show(p)
  const line = host.querySelector('[data-liquidity-line]')!
  const rows = [...host.querySelectorAll('[data-liquidity-view]')]
  expect(rows.map((r) => r.getAttribute('data-liquidity-view'))).toEqual(['level', 'drain', 'tightness'])
  rows.forEach((r) => {
    expect(r.tagName).toBe(line.tagName)
    expect(shape(r)).toEqual(shape(line))
  })
  const views: View[] = p.liquidity.views
  expect(rows[0]!.children[0]!.textContent).toBe(views[0]!.label)
  expect(rows[1]!.children[1]!.textContent).toBe(views[1]!.headline)
  expect(rows[2]!.children[1]!.textContent).toBe(views[2]!.text)
  expect(rows[2]!.children[2]!.textContent).toBe(views[2]!.summary)
})

it('lists the rows of each row as a folded tap, closed by default', async () => {
  // covers: A2
  const p = v4('golden')
  await show(p)
  const tap = host.querySelector('[data-liquidity-tap]')!
  const items = [...host.querySelectorAll('[data-liquidity-view-tap]')]
  expect(items).toHaveLength(3)
  const views: View[] = p.liquidity.views
  items.forEach((item, i) => {
    expect(item.className).toBe(tap.className)
    expect(item.getAttribute('data-state')).toBe('closed')
    expect(item.querySelector('[data-slot=accordion-trigger]')!.textContent).toBe(views[i]!.label)
    for (const r of views[i]!.rows) expect(item.textContent).not.toContain(r.text)
  })
  const drain = items[1]!
  await act(async () => {
    drain.querySelector<HTMLElement>('[data-slot=accordion-trigger]')!.click()
  })
  for (const r of views[1]!.rows) {
    expect(drain.textContent).toContain(r.label)
    expect(drain.textContent).toContain(r.text)
  }
  expect(drain.textContent).toContain('2026-11-12')
})

it('shows a gap row as its reason text', async () => {
  const p = v4('gap')
  await show(p)
  const tight = host.querySelector('[data-liquidity-view=tightness]')!
  const v: View = p.liquidity.views[2]
  expect(tight.textContent).toContain((v.text as { text: string }).text)
})
