// The three rows are the strings of the contract fixtures; the block computes, parses and compares nothing.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, expect, it } from 'vitest'
import { LiquidityBlock } from '@/pages/macro/LiquidityBlock'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
const v3 = (name: string) =>
  JSON.parse(
    readFileSync(
      path.resolve(import.meta.dirname, `../../../../contracts/fixtures/page.macro_page.v3.${name}.json`),
      'utf8',
    ),
  )
type View = {
  key: string
  label: string
  text: string | { text: string }
  state_word: string | null
  rule_version: string | null
  rows: { label: string; text: string; data_day: string | null }[]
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

it('renders the three rows with the text the page gives, in order', async () => {
  // covers: A3
  const p = v3('golden')
  await show(p)
  const rows = [...host.querySelectorAll('[data-liquidity-view]')]
  expect(rows.map((r) => r.getAttribute('data-liquidity-view'))).toEqual([
    'level',
    'drain',
    'tightness',
  ])
  p.liquidity.views.forEach((v: View, i: number) => {
    expect(rows[i]!.textContent).toContain(v.label)
    expect(rows[i]!.textContent).toContain(v.text as string)
  })
  expect(host.textContent).toContain(p.liquidity.background_text)
})

it('shows the evidence rows with their observation days inside the row', async () => {
  // covers: A3
  const p = v3('golden')
  await show(p)
  const tight = host.querySelector('[data-liquidity-view=tightness]')!
  const v: View = p.liquidity.views[2]
  expect(tight.textContent).not.toContain(v.rule_version!)
  await act(async () => {
    tight.querySelector<HTMLElement>('[data-slot=accordion-trigger]')!.click()
  })
  expect(tight.textContent).toContain(v.rule_version!)
  for (const r of v.rows) {
    expect(tight.textContent).toContain(r.text)
    expect(tight.textContent).toContain(r.data_day!)
  }
})

it('shows a gap row as its reason text and no state word', async () => {
  // covers: A3
  const p = v3('gap')
  await show(p)
  const tight = host.querySelector('[data-liquidity-view=tightness]')!
  const v: View = p.liquidity.views[2]
  expect(tight.textContent).toContain((v.text as { text: string }).text)
  expect(tight.querySelector('[data-liquidity-state]')).toBeNull()
})
