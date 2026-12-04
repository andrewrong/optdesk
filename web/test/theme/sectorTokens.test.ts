// @vitest-environment node
import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'

const src = (path: string) => readFileSync(new URL(`../../src/${path}`, import.meta.url), 'utf8')
const css = src('styles/theme.css')
const darkStart = css.indexOf('@media (prefers-color-scheme: dark) {\n  :root {')
const light = css.slice(css.indexOf(':root {'), darkStart)
const dark = css.slice(darkStart)

const FUNDS = ['xlk', 'xly', 'xlv', 'xli', 'xlb', 'xlp', 'xlu', 'xlre', 'xle', 'xlf', 'xlc']

describe('sector colour tokens', () => {
  // covers: A2
  it.each([...FUNDS, 'ring'])('defines --sector-%s in the light and the dark block', (name) => {
    const decl = new RegExp(`^\\s*--sector-${name}:\\s*#[0-9a-f]{6};`, 'm')
    expect(light).toMatch(decl)
    expect(dark).toMatch(decl)
  })

  // covers: A2
  it('has RotationMap read the tokens, with no hex constant', () => {
    const page = src('pages/market_state/RotationMap.tsx')
    expect(page).toContain('var(--sector-')
    expect(page).not.toMatch(/#[0-9a-fA-F]{6}/)
  })
})
