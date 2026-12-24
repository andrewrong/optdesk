// What the company table and the company groups of the overview share. Every word is a payload field.
import { Badge } from '@/components/ui/badge'
import { SourceBadge, verdictVariants } from '@/pages/candidates/CompanyStrip'
import type { OverviewCompany } from '@/generated/option_candidates_page.v2'

// The mark of a value the payload leaves null.
export const NONE = '·'
export const toneClasses = { warn: 'text-warn', success: 'text-success' } as const

// The id of the group of a company; the two markets have their own.
export const groupAnchor = (market: 'us' | 'jp' | undefined, anchor: string) => `overview-${market ?? 'us'}-${anchor}`

// Whether a click on a clickable line is for the line itself: not on a control or a hint inside it, not in a
// tooltip drawn outside it, and not the end of selecting text.
export function isRowClick(event: React.MouseEvent<HTMLElement>): boolean {
  const target = event.target as Element
  if (!event.currentTarget.contains(target) || target.closest('a, button, [data-hint], [data-recapture-box]')) return false
  return !window.getSelection()?.toString()
}

export function VerdictPill({ verdict }: { verdict: OverviewCompany['verdict'] }) {
  return (
    <Badge variant={verdictVariants[verdict.tone]} data-pill>
      {verdict.glyph} {verdict.word}
    </Badge>
  )
}

export function BuyPrice({ company }: { company: OverviewCompany }) {
  return (
    <span className="inline-flex items-center gap-1">
      <span className="num font-semibold">{company.buy_price ?? NONE}</span>
      {company.buy_source ? <SourceBadge badge={company.buy_source} /> : null}
    </span>
  )
}
