// The overview of the tier view (R-optdesk-374): the company table and the contract groups, which share the
// reader's choice so that a company can bring its own hidden group back before the browser goes to it.
import { useEffect, useState } from 'react'
import { flushSync } from 'react-dom'
import { OverviewCompanies } from '@/pages/candidates/OverviewCompanies'
import { OverviewGroups } from '@/pages/candidates/OverviewGroups'
import { initialView, shownRows, type OverviewView } from '@/pages/candidates/overviewView'
import type { Overview, TierView } from '@/generated/option_candidates_page.v2'

const HIGHLIGHT_MS = 2000

export function OverviewSection({ tiers, overview, market }: { tiers: TierView; overview: Overview; market?: 'us' | 'jp' }) {
  const [view, setView] = useState(() => ({ ...initialView, tier: overview.default_tier ?? initialView.tier }))
  // The group just gone to is marked for a moment; a new object each time starts the moment again.
  const [picked, setPicked] = useState<{ key: string } | null>(null)
  useEffect(() => {
    if (!picked) return undefined
    const id = setTimeout(() => setPicked(null), HIGHLIGHT_MS)
    return () => clearTimeout(id)
  }, [picked])
  // The companies shown past the filters, until the reader takes one back or changes the filters.
  const [relaxed, setRelaxed] = useState<ReadonlySet<string>>(new Set())
  const relax = (key: string, on: boolean) =>
    setRelaxed((keys) => new Set(on ? [...keys, key] : [...keys].filter((k) => k !== key)))
  const change = (next: OverviewView) => {
    setView(next)
    setRelaxed(new Set())
  }
  const reveal = (key: string) => {
    setPicked({ key })
    const group = overview.groups.find((g) => g.key === key)
    // Drawn at once: the link is followed right after the click handler and needs its target on the page.
    if (group && shownRows(group, view).length === 0) flushSync(() => relax(key, true))
  }
  return (
    <>
      <OverviewCompanies overview={overview} market={market} onPick={reveal} />
      <OverviewGroups
        tiers={tiers}
        overview={overview}
        market={market}
        view={view}
        onChange={change}
        highlighted={picked?.key}
        relaxed={relaxed}
        onUnrelax={(key) => relax(key, false)}
      />
    </>
  )
}
