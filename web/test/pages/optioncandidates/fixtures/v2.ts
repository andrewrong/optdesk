import type * as V1 from '../../../../src/generated/option_candidates_page.v1'
import type * as V2 from '../../../../src/generated/option_candidates_page.v2'

// The fixtures are written in the v1 shape, which says every text of a row in place; tiersV2 sends them in the v2
// shape the builder writes (internal/pages/option_candidates_page/tiersv2.go): badges and fields once in badge_defs
// and field_defs, each use an index, and a row keeps only what its layout reads of it. The tests render the v2 view
// and read the expected texts from the v1 one, so they show that v2 draws what v1 drew.

type Use = { cells: boolean; fields: boolean; line: boolean }

// usesOf is uses of tiersv2.go: what the web reads of each row of v.
function usesOf(v: V1.TierView): (tier: V1.Tier, row: V1.TierRow) => Use {
  const by = v.by_company
  if (!by) {
    return (tier, row) => {
      const wide = !row.tier && tier.collapsed
      return { cells: true, fields: !wide, line: wide }
    }
  }
  const shown = new Set(by.blocks.flatMap((b) => b.row_ids))
  const folded = new Set(by.blocks.flatMap((b) => b.folded?.row_ids ?? []))
  return (_tier, row) => ({ cells: shown.has(row.id), fields: shown.has(row.id), line: folded.has(row.id) })
}

function pairV2(p: V1.Pair): V2.TierPair {
  return { main: p.main, ...(p.sub !== null ? { sub: p.sub } : {}), ...(p.gap ? { gap: p.gap } : {}) }
}

export function tiersV2(v: V1.TierView): V2.TierView {
  const badgeDefs: V2.Badge[] = []
  const fieldDefs: V2.FieldDef[] = []
  const badgeAt = new Map<string, number>()
  const fieldAt = new Map<string, number>()
  const badge = (b: V1.Badge): number => {
    const def = { code: b.code, label: b.label, gloss: b.gloss, tone: b.tone }
    const key = JSON.stringify(def)
    const at = badgeAt.get(key)
    if (at !== undefined) return at
    badgeAt.set(key, badgeDefs.push(def) - 1)
    return badgeDefs.length - 1
  }
  const field = (f: V1.Field): number => {
    const def = { id: f.id, label: f.label, hint: f.hint }
    const key = JSON.stringify(def)
    const at = fieldAt.get(key)
    if (at !== undefined) return at
    fieldAt.set(key, fieldDefs.push(def) - 1)
    return fieldDefs.length - 1
  }
  const rowField = (f: V1.Field): V2.RowField => {
    const def = field(f)
    const badges = f.badges.map(badge)
    return f.gap === null && badges.length === 0 ? [def, f.value] : [def, f.value, f.gap, badges]
  }
  const row = (r: V1.TierRow, use: Use): V2.TierRow => {
    const out: V2.TierRow = { id: r.id }
    if (use.cells) {
      out.contract = r.contract
      out.margin = pairV2(r.margin)
      out.below_spot = pairV2(r.below_spot)
      out.premium = pairV2(r.premium)
      if (r.badges.length > 0) out.badges = r.badges.map(badge)
      if (r.notes.length > 0) out.notes = r.notes.map(badge)
      if (r.tier) out.tier = r.tier
    }
    if (use.fields && r.fields.length > 0) out.fields = r.fields.map(rowField)
    if (use.line && r.line !== null) out.line = r.line
    return out
  }
  const use = usesOf(v)
  const tiers = v.tiers.map((t) => ({ ...t, rows: t.rows.map((r) => row(r, use(t, r))) }))
  return { ...v, tiers, badge_defs: badgeDefs, field_defs: fieldDefs }
}
