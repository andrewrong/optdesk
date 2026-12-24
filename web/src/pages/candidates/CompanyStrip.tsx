// The company card: two lines per company. Line 1 is the verdict pill, the ticker, the buy price with its source,
// the spot and the next earnings; line 2 is the valuation line with its note and the three counts. Every word is a
// payload field (the labels come from strip_labels); nothing is derived or computed here.
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { RecaptureButton } from '@/pages/candidates/Recapture'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import type { Badge as BadgeT, Company, TierView, Verdict } from '@/generated/option_candidates_page.v2'

export type StripLabels = NonNullable<TierView['strip_labels']>

const tones = { warn: 'warn', info: 'secondary', none: 'outline' } as const
const pillVariants = { fits: 'success', check: 'warn', grey: 'outline' } as const
export const verdictVariants = { success: 'success', warn: 'warn', muted: 'outline' } as const
const verdictEdges = { success: 'border-l-success', warn: 'border-l-warn', muted: 'border-l-muted-foreground' } as const

// What a by_company block gives the strip: the verdict, its text as the third line, and the best yield.
export type StripVerdict = { verdict: Verdict; text: string; bestYield: string | null; stockUrl?: string }

const edges = { fits: 'border-l-success', check: 'border-l-warn', grey: 'border-l-muted-foreground' } as const

export function SourceBadge({ badge }: { badge: BadgeT }) {
  return (
    <TooltipProvider>
      <Tooltip>
        <TooltipTrigger asChild>
          <span data-hint={badge.gloss} tabIndex={0} className="cursor-help">
            <Badge variant={tones[badge.tone]} data-buy-source={badge.code}>
              {badge.label}
            </Badge>
          </span>
        </TooltipTrigger>
        <TooltipContent>{badge.gloss}</TooltipContent>
      </Tooltip>
    </TooltipProvider>
  )
}

function Counts({ company, labels }: { company: Company; labels: StripLabels | undefined }) {
  const parts = company.count_parts
  if (!parts || !labels) return null
  return (
    <span data-counts className="text-muted-foreground">
      {labels.contracts} <span className="num">{parts.fits}</span> {labels.fits} · <span className="num">{parts.check}</span>{' '}
      {labels.check} · <span className="num">{parts.grey}</span> {labels.grey}{' '}
      <span data-grey-hint>{labels.grey_hint}</span>
    </span>
  )
}

export function CompanyStrip({ company, labels, verdict, market }: { company: Company; labels?: StripLabels; verdict?: StripVerdict; market?: 'us' | 'jp' }) {
  const v = company.valuation
  const tier = verdict ? undefined : company.tier
  const edge = verdict ? verdictEdges[verdict.verdict.tone] : tier && edges[tier.id]
  return (
    <Card data-company={company.key} className={cn(edge && 'border-l-4', edge)}>
      <CardContent className="flex flex-col gap-1 text-sm">
        <div data-line="1" className="flex flex-wrap items-center gap-x-4 gap-y-1">
          {tier ? (
            <Badge variant={pillVariants[tier.id]} data-tier={tier.id} data-pill>
              {tier.glyph} {tier.word}
            </Badge>
          ) : null}
          {verdict ? (
            <Badge variant={verdictVariants[verdict.verdict.tone]} data-verdict={verdict.verdict.id} data-pill>
              {verdict.verdict.glyph} {verdict.verdict.word}
            </Badge>
          ) : null}
          {verdict && verdict.bestYield !== null ? (
            <span data-best-yield className="num">
              {verdict.bestYield}
            </span>
          ) : null}
          {verdict?.stockUrl ? (
            <a href={verdict.stockUrl} data-stock-link className="num font-semibold underline-offset-2 hover:underline">
              {company.ticker}
            </a>
          ) : (
            <span className="num font-semibold">{company.ticker}</span>
          )}
          <span data-buy className="flex items-center gap-2">
            {labels ? <span className="text-muted-foreground">{labels.buy_price}</span> : null}
            <span className="num">{company.buy_price ?? company.price_note}</span>
            {company.source_badge ? <SourceBadge badge={company.source_badge} /> : null}
          </span>
          {company.spot_text ? (
            <span data-spot>
              {labels ? <span className="text-muted-foreground">{labels.spot} </span> : null}
              <span className="num">{company.spot_text}</span>
              {company.spot_note ? <span className="text-muted-foreground"> {company.spot_note}</span> : null}
              {company.spot_stale ? <span data-spot-stale className="text-destructive"> 现价已过时</span> : null}
              {company.quote_at ? <span data-quote-at className="text-muted-foreground"> 期权报价 {company.quote_at}</span> : null}
            </span>
          ) : null}
          <span data-earnings>
            {labels ? <span className="text-muted-foreground">{labels.next_earnings} </span> : null}
            <span className="num">{company.earnings_text}</span>
          </span>
        </div>
        <div data-line="2" className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
          {v ? (
            <span data-valuation className="flex flex-wrap items-baseline gap-x-2">
              <span className="text-muted-foreground">{v.line_label}</span>
              <span className="num">{v.line_text}</span>
              {v.note ? (
                <span data-run-state={v.run_state} data-valuation-note className="text-muted-foreground">
                  {v.note}
                </span>
              ) : null}
            </span>
          ) : null}
          {verdict ? null : <Counts company={company} labels={labels} />}
        </div>
        {verdict ? (
          <div data-line="3" data-verdict-text>
            {verdict.text}
          </div>
        ) : null}
        {market || company.all_url ? (
          <div data-line="recapture" className="flex flex-wrap items-center gap-2">
            {market ? <RecaptureButton market={market} symbol={company.ticker} /> : null}
            {company.all_url ? (
              <Button asChild size="xs" variant="outline" data-view-all={company.key}>
                <a href={company.all_url}>查看全部</a>
              </Button>
            ) : null}
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}
