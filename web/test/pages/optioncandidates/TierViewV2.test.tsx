// Page v2 (R-optdesk-23) sends the badges and fields of the tier rows once in badge_defs and field_defs. These tests
// render the v2 view and compare every drawn row, in order, with what the v1 view of the same fixture says: the same
// candidates, the same numbers and texts, the same order.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { OptionCandidatesPage } from '@/pages/candidates/OptionCandidatesPage'
import { TierView } from '@/pages/candidates/TierView'
import type * as V1 from '../../../src/generated/option_candidates_page.v1'
import type * as V2 from '../../../src/generated/option_candidates_page.v2'
import { validate } from '../../../src/types/option_candidates_page'
import { bycompany, bycompanyV1, tierCompanies, tierCompaniesV1 } from './fixtures/bycompany'
import { ok } from './fixtures/ok'
import { tiers, tiersV1 } from './fixtures/tiers'
import { tiersV2 } from './fixtures/v2'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
let root: Root | undefined
let host: HTMLElement | undefined
async function show(node: React.ReactNode): Promise<HTMLElement> {
  const el = document.createElement('div')
  document.body.append(el)
  host = el
  await act(async () => {
    root = createRoot(el)
    root.render(node)
  })
  return el
}
afterEach(async () => {
  await act(async () => root?.unmount())
  root = undefined
  host?.remove()
})

// openAll opens every closed accordion (tier groups, company lines, folded rows, row expansions).
async function openAll(page: HTMLElement) {
  for (let i = 0; i < 500; i++) {
    const closed = page.querySelector('button[aria-expanded="false"]')
    if (!closed) return
    await act(async () => (closed as HTMLElement).click())
  }
  throw new Error('accordions did not open')
}

// What one drawn row shows: a folded row is its line; any other row is its cells, badges and expansion.
type Seen = { id: string; contract?: string; cells?: string[]; badges?: string[]; fields?: string[][]; line?: string }

const badgeText = (code: string, label: string, gloss: string | null) => `${code}|${label}|${gloss}`

function seenOf(page: HTMLElement): Seen[] {
  return [...page.querySelectorAll('[data-row]')].map((el) => {
    const id = el.getAttribute('data-row')!
    if (el.hasAttribute('data-line')) return { id, line: el.textContent ?? '' }
    const text = (sel: string) => el.querySelector(sel)?.textContent ?? ''
    const badges = [...el.querySelectorAll('[data-cell=badges] [data-badge]')].map((b) =>
      badgeText(b.getAttribute('data-badge')!, b.textContent ?? '', b.closest('[data-hint]')?.getAttribute('data-hint') ?? null),
    )
    const seen: Seen = {
      id,
      contract: text('[data-cell=contract]'),
      cells: ['margin', 'below_spot', 'premium'].map((c) => text(`[data-cell=${c}]`)),
      badges,
    }
    const expand = el.querySelector('[data-expand]')!
    const line = expand.querySelector('[data-line]')
    if (line) return { ...seen, line: line.textContent ?? '' }
    const fields = [...expand.querySelectorAll('[data-field]')].map((f) => [
      f.getAttribute('data-field')!,
      f.querySelector('[data-field-label]')!.textContent ?? '',
      f.querySelector('[data-field-label] [data-hint]')?.getAttribute('data-hint') ?? 'null',
      f.children[1]!.querySelector('span')!.textContent ?? '',
      ...[...f.querySelectorAll('[data-badge]')].map((b) =>
        badgeText(b.getAttribute('data-badge')!, b.textContent ?? '', b.closest('[data-hint]')?.getAttribute('data-hint') ?? null),
      ),
    ])
    return { ...seen, fields }
  })
}

// What v1 drew for row r: its line when folded, else its cells, badges and either its line (wide) or its fields.
function expectedRow(r: V1.TierRow, folded: boolean, wide: boolean): Seen {
  if (folded) return { id: r.id, line: r.line ?? '' }
  const pair = (p: V1.Pair) => (p.gap ? p.gap.text : p.main + (p.sub ?? ''))
  const seen: Seen = {
    id: r.id,
    contract: `${r.contract.name}${r.contract.strike} ${r.contract.expiry} ${r.contract.dte}`,
    cells: [pair(r.margin), pair(r.below_spot), pair(r.premium)],
    badges: [...r.badges, ...r.notes].map((b) => badgeText(b.code, b.label, b.gloss)),
  }
  if (wide) return { ...seen, line: r.line ?? '' }
  const fields = r.fields.map((f) => [
    f.id,
    f.label,
    f.hint ?? 'null',
    f.gap ? f.gap.text : (f.value ?? ''),
    ...f.badges.map((b) => badgeText(b.code, b.label, b.gloss)),
  ])
  return { ...seen, fields }
}

// The rows v1 drew, in the order it drew them (TierView, CompanyBlock, TierRows of the v1 page).
function expectedOf(v: V1.TierView): Seen[] {
  const all = v.tiers.flatMap((t) => t.rows.map((r) => ({ t, r })))
  const find = (id: string) => all.find((x) => x.r.id === id)
  if (v.by_company) {
    return v.by_company.blocks.flatMap((b) => [
      ...b.row_ids.flatMap((id) => find(id) ?? []).map(({ r }) => expectedRow(r, false, false)),
      ...(b.folded?.row_ids ?? []).flatMap((id) => find(id) ?? []).map(({ r }) => expectedRow(r, true, false)),
    ])
  }
  return v.tiers.flatMap((t) => {
    const rows = t.companies && t.companies.length > 0 ? t.companies.flatMap((c) => c.row_ids.flatMap((id) => t.rows.find((r) => r.id === id) ?? [])) : t.rows
    return rows.map((r) => expectedRow(r, false, !r.tier && t.collapsed))
  })
}

const cases: [string, V2.TierView, V1.TierView][] = [
  ['flat tiers', tiers, tiersV1],
  ['company blocks', bycompany, bycompanyV1],
  ['company lines in tiers', tierCompanies, tierCompaniesV1],
]

describe('TierView reads page v2', () => {
  it.each(cases)('TestV2DrawsWhatV1Drew %s', async (_name, v2, v1) => {
    const page = await show(<TierView tiers={v2} />)
    await openAll(page)
    const want = expectedOf(v1)
    expect(want.length).toBeGreaterThan(0)
    expect(seenOf(page)).toEqual(want)
  })

  it('TestV2SharesBadgesAndFields', () => {
    // f1 and c1 use the field iv; it is sent once and both rows point at it.
    const iv = tiers.field_defs.findIndex((d) => d.id === 'iv')
    const uses = tiers.tiers.flatMap((t) => t.rows).flatMap((r) => r.fields ?? []).filter((f) => f[0] === iv)
    expect(tiers.field_defs.filter((d) => d.id === 'iv')).toHaveLength(1)
    expect(uses).toHaveLength(2)
    // A folded row of the company blocks is its id and line only.
    const a4 = bycompany.tiers.flatMap((t) => t.rows).find((r) => r.id === 'a4')!
    expect(a4).toEqual({ id: 'a4', line: 'bc 折叠行 a4' })
  })

  it('TestV2PageValidatesAndDraws', async () => {
    const page = { ...ok, short_put_tiers: tiers }
    expect(validate(page).ok).toBe(true)
    expect(validate({ ...page, schema_version: 1 }).ok).toBe(false)
    const drawn = await show(<OptionCandidatesPage payload={page as never} />)
    expect(drawn.querySelector('[data-tier-view]')).not.toBeNull()
    expect(drawn.querySelectorAll('section[data-tier=fits] [data-row]')).toHaveLength(2)
  })

  it('TestBuilderFixtureDrawsEveryRow', async () => {
    // The contracts fixture is the builder's own v2 page (TestContractsFixtureV2 keeps them equal).
    const file = path.resolve(import.meta.dirname, '../../../../contracts/fixtures/page.option_candidates_page.v2.ok.json')
    const payload = JSON.parse(readFileSync(file, 'utf8')) as V2.OptionCandidatesPage
    expect(validate(payload).ok).toBe(true)
    // Without its overview, which would take the place of the company blocks.
    const v = { ...payload.short_put_tiers!, overview: undefined }
    const blocks = v.by_company!.blocks
    const page = await show(<TierView tiers={v} />)
    await openAll(page)
    const seen = seenOf(page)
    const want = blocks.flatMap((b) => [...b.row_ids, ...(b.folded?.row_ids ?? [])])
    expect(seen.map((s) => s.id)).toEqual(want)
    const rows = v.tiers.flatMap((t) => t.rows)
    for (const s of seen) {
      const row = rows.find((r) => r.id === s.id)!
      if (s.fields === undefined) {
        // A folded fit row has no line (only grey rows carry one); like v1, it is drawn as an empty line.
        expect(s.line).toBe(row.line ?? '')
        continue
      }
      expect(s.contract).toContain(row.contract!.name)
      expect(s.fields.map((f) => f[0])).toEqual((row.fields ?? []).map((f) => v.field_defs[f[0]]!.id))
      expect(s.badges).toHaveLength((row.badges ?? []).length + (row.notes ?? []).length)
    }
  })

  it('TestV1FixtureConvertsLikeTheBuilder', () => {
    // A field with no gap and no badge is [def, value]; one with a gap or a badge is [def, value, gap, badges].
    const f1 = tiersV2(tiersV1).tiers[0]!.rows[0]!
    expect(f1.fields!.map((f) => f.length)).toEqual([2, 4, 4])
    expect(f1.line).toBeUndefined()
  })
})
