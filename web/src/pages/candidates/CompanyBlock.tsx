// One company block of the by_company layout (docs/design/candidates-by-company.md#5): the strip with the verdict, the
// rows named by row_ids in payload order, then the folded rows under one closed accordion. A row is found by id in
// tiers[].rows (a join, the only data step); every text is a payload field. A drawn row's badges and fields
// are looked up in the TierView's badge_defs and field_defs (page v2); a folded row is its line.
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { CompanyStrip } from '@/pages/candidates/CompanyStrip'
import { DataRow } from '@/pages/candidates/TierRows'
import type { CompanyBlock as BlockT, TierRow, TierView } from '@/generated/option_candidates_page.v2'

function rowsOf(tiers: TierView, ids: string[]): TierRow[] {
  const all = tiers.tiers.flatMap((tier) => tier.rows)
  return ids.flatMap((id) => all.find((row) => row.id === id) ?? [])
}

export function CompanyBlock({ block, tiers, market }: { block: BlockT; tiers: TierView; market?: 'us' | 'jp' }) {
  const company = tiers.companies.find((c) => c.key === block.company)
  if (!company) return null
  const folded = block.folded
  return (
    <section data-company-block={block.company} className="min-w-0 space-y-1">
      <CompanyStrip
        company={company}
        labels={tiers.strip_labels}
        market={market}
        verdict={{ verdict: block.verdict, text: block.verdict_text, bestYield: block.best_yield, stockUrl: block.stock_url }}
      />
      {company.put_distance && company.put_distance.hidden > 0 ? (
        <p data-put-distance className="px-2 text-xs text-muted-foreground">
          {company.put_distance.text}
        </p>
      ) : null}
      <Accordion type="single" collapsible data-block-collapse>
        <AccordionItem value="rows">
          <AccordionTrigger data-block-toggle className="py-1 text-xs text-muted-foreground">
            <span>{`其余 ${block.row_ids.length} 个，展开查看`}</span>
          </AccordionTrigger>
          <AccordionContent className="h-auto space-y-1">
            {rowsOf(tiers, block.row_ids).map((row) => (
            <DataRow key={row.id} tier={null} row={row} defs={tiers} fit />
          ))}
          {folded ? (
            <Accordion type="single" collapsible data-block-folded>
              <AccordionItem value="folded">
                <AccordionTrigger className="text-muted-foreground">
                  <span className="flex flex-wrap items-baseline gap-2">
                    <span>{folded.title}</span>
                    <span data-folded-summary className="text-xs font-normal">
                      {folded.summary}
                    </span>
                  </span>
                </AccordionTrigger>
                <AccordionContent>
                  {rowsOf(tiers, folded.row_ids).map((row) => (
                    <p key={row.id} data-row={row.id} data-line className="p-2 text-sm">
                      {row.line}
                    </p>
                  ))}
                </AccordionContent>
              </AccordionItem>
            </Accordion>
          ) : null}
          </AccordionContent>
        </AccordionItem>
      </Accordion>
    </section>
  )
}
