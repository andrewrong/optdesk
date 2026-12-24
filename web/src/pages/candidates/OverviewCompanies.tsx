// The company table of the overview (R-optdesk-374): one line per company in payload order, the ticker linking to
// its group below. It renders payload texts and computes nothing.
import { Card, CardContent } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { BuyPrice, NONE, VerdictPill, groupAnchor, isRowClick, toneClasses } from '@/pages/candidates/overviewParts'
import { RecaptureButton } from '@/pages/candidates/Recapture'
import { cn } from '@/lib/utils'
import type { Overview } from '@/generated/option_candidates_page.v2'

const leftColumns = new Set(['company', 'verdict'])

export function OverviewCompanies({
  overview,
  market,
  onPick,
}: {
  overview: Overview
  market?: 'us' | 'jp'
  onPick: (key: string) => void
}) {
  const { texts } = overview
  const quoteColumn = texts.company_columns.some((column) => column.id === 'quote_time')
  // A company without a single row has no group to go to.
  const linked = new Set(overview.groups.filter((group) => group.rows.length > 0).map((group) => group.key))
  return (
    <section data-overview-companies className="min-w-0 space-y-2">
      <h2 className="text-xl font-semibold">{texts.companies_title}</h2>
      <p className="text-xs text-muted-foreground">{texts.companies_note}</p>
      <Card>
        <CardContent>
          <Table>
            <TableHeader>
              <TableRow>
                {texts.company_columns.map((column) => (
                  <TableHead key={column.id} className={cn(!leftColumns.has(column.id) && 'text-right')}>
                    {column.label}
                  </TableHead>
                ))}
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {overview.companies.map((company) => (
                <TableRow
                  key={company.key}
                  className={cn(linked.has(company.key) && 'cursor-pointer')}
                  // The rest of the line is the ticker link, which stays the way in for the keyboard.
                  onClick={(event) => {
                    if (isRowClick(event)) event.currentTarget.querySelector<HTMLAnchorElement>('a[data-company-link]')?.click()
                  }}
                >
                  <TableCell>
                    {linked.has(company.key) ? (
                      <a
                        data-company-link
                        href={`#${groupAnchor(market, company.anchor)}`}
                        className="num font-semibold text-primary hover:underline"
                        onClick={() => onPick(company.key)}
                      >
                        {company.ticker}
                      </a>
                    ) : (
                      <span className="num font-semibold">{company.ticker}</span>
                    )}
                  </TableCell>
                  <TableCell>
                    <VerdictPill verdict={company.verdict} />
                    {company.reason ? (
                      <div data-reason className="w-80 text-xs whitespace-normal text-muted-foreground">
                        {company.reason}
                      </div>
                    ) : null}
                  </TableCell>
                  <TableCell className="num text-right">{company.spot}</TableCell>
                  {quoteColumn ? (
                    <TableCell className={cn('text-right tabular-nums', company.quote_eod && 'text-warn')}>
                      {company.quote_short ?? NONE}
                    </TableCell>
                  ) : null}
                  <TableCell className="text-right">
                    <BuyPrice company={company} />
                  </TableCell>
                  <TableCell className={cn('num text-right', company.spot_vs_buy && toneClasses[company.spot_vs_buy.tone])}>
                    {company.spot_vs_buy?.text ?? NONE}
                  </TableCell>
                  <TableCell className="num text-right">{company.next_earnings}</TableCell>
                  <TableCell className="num text-right font-semibold">{company.best_yield ?? NONE}</TableCell>
                  {(['fits', 'check', 'wide', 'grey'] as const).map((kind) => (
                    <TableCell key={kind} className="num text-right">
                      {company.counts[kind]}
                    </TableCell>
                  ))}
                  <TableCell className="text-right">
                    {market ? <RecaptureButton market={market} symbol={company.ticker} /> : null}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </section>
  )
}
