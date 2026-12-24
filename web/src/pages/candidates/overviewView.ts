// What the reader chose for the overview's contract table and which rows that choice shows. Rows are taken in the
// order of the payload and shown or hidden by its flags; no value is compared here.
import type { OverviewGroup, OverviewOrders, OverviewRow } from '@/generated/option_candidates_page.v2'

// The scope, the tier ("all" or a tier id), the flag filters that are on and the order inside a group.
export type OverviewView = { all: boolean; tier: string; flags: string[]; sort: keyof OverviewOrders }

export const initialView: OverviewView = { all: false, tier: 'all', flags: [], sort: 'yield' }

// Whether the row passes the chosen scope, tier and flag filters.
function shown(row: OverviewRow, view: OverviewView): boolean {
  if (!view.all && !row.in_range) return false
  if (view.tier !== 'all' && row.tier.id !== view.tier) return false
  if (view.flags.includes('below_buy') && !row.flags.below_buy) return false
  return !(view.flags.includes('earnings_before_expiry') && row.flags.earnings_before_expiry)
}

// The rows of a group that the view shows, in its chosen order. A group without any is not drawn.
export function shownRows(group: OverviewGroup, view: OverviewView): OverviewRow[] {
  return group.orders[view.sort]
    .flatMap((id) => group.rows.find((row) => row.id === id) ?? [])
    .filter((row) => shown(row, view))
}

// The view that has a group the filters hide on the page, changing as little as it can: the same view, else the scope opened to
// all, else the filters cleared as well. Undefined when the group has no row to show at all.
export function revealing(group: OverviewGroup, view: OverviewView): OverviewView | undefined {
  const cleared = { ...view, tier: 'all', flags: [] }
  return [view, { ...view, all: true }, cleared, { ...cleared, all: true }].find(
    (candidate) => shownRows(group, candidate).length > 0,
  )
}
