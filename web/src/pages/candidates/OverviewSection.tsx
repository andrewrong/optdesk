// The overview of the tier view (R-optdesk-374): the company table and the contract groups, which share the
// reader's choice so that a ticker can bring a hidden group back before the browser goes to it.
import { useState } from 'react'
import { flushSync } from 'react-dom'
import { OverviewCompanies } from '@/pages/candidates/OverviewCompanies'
import { OverviewGroups } from '@/pages/candidates/OverviewGroups'
import { initialView, revealing } from '@/pages/candidates/overviewView'
import type { Overview, TierView } from '@/generated/option_candidates_page.v2'

export function OverviewSection({ tiers, overview, market }: { tiers: TierView; overview: Overview; market?: 'us' | 'jp' }) {
  const [view, setView] = useState(() => ({ ...initialView, tier: overview.default_tier ?? initialView.tier }))
  const reveal = (key: string) => {
    const group = overview.groups.find((g) => g.key === key)
    const next = group && revealing(group, view)
    // Drawn at once: the link is followed right after the click handler and needs its target on the page.
    if (next) flushSync(() => setView(next))
  }
  return (
    <>
      <OverviewCompanies overview={overview} market={market} onPick={reveal} />
      <OverviewGroups tiers={tiers} overview={overview} market={market} view={view} onChange={setView} />
    </>
  )
}
