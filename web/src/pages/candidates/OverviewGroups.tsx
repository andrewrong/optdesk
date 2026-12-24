// The contracts of the overview, one group per company in the order of overview.groups (R-optdesk-374). A group's
// rows are drawn in the order of its orders and shown or hidden by their flags; no value is compared here.
import { Card, CardContent } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { OverviewControls } from '@/pages/candidates/OverviewControls'
import { BuyPrice, NONE, VerdictPill, groupAnchor, toneClasses } from '@/pages/candidates/overviewParts'
import { shownRows, type OverviewView } from '@/pages/candidates/overviewView'
import { cn } from '@/lib/utils'
import type {
  Overview,
  OverviewCompany,
  OverviewPair,
  OverviewRow,
  OverviewTexts,
} from '@/generated/option_candidates_page.v2'

const leftColumns = new Set(['tier', 'out_reason'])
const tierVariants: Record<string, 'success' | 'warn'> = { fits: 'success', check: 'warn', wide_spread_limit: 'warn' }
const countKinds = ['fits', 'check', 'wide', 'grey'] as const

function Pair({ pair }: { pair: OverviewPair }) {
  return (
    <TableCell className="text-right align-top">
      <div className="num">{pair.main}</div>
      {pair.sub !== null ? <div className="num text-xs text-muted-foreground">{pair.sub}</div> : null}
    </TableCell>
  )
}

function Row({ row, texts }: { row: OverviewRow; texts: OverviewTexts }) {
  return (
    <TableRow
      data-overview-row={row.id}
      data-out-of-range={row.in_range ? undefined : true}
      className={cn(!row.in_range && 'bg-muted/40 text-muted-foreground')}
    >
      <TableCell className="align-top">
        {row.in_range ? (
          <Badge variant={tierVariants[row.tier.id] ?? 'outline'}>
            {row.tier.glyph} {row.tier.word}
          </Badge>
        ) : (
          <Badge variant="outline" className="text-muted-foreground">
            {texts.outside_badge}
          </Badge>
        )}
      </TableCell>
      <TableCell className="num text-right align-top">{row.contract.strike}</TableCell>
      <TableCell className="num text-right align-top">
        {row.contract.expiry} <span className="text-xs text-muted-foreground">{row.contract.dte}</span>
        {row.flags.earnings_before_expiry ? (
          <Badge variant="down" className="ml-1">
            {texts.earnings_badge}
          </Badge>
        ) : null}
      </TableCell>
      <Pair pair={row.margin} />
      <Pair pair={row.below_spot} />
      <Pair pair={row.premium} />
      <TableCell className="num text-right align-top font-semibold">{row.yield ?? NONE}</TableCell>
      <TableCell className="align-top whitespace-normal text-warn">{row.out_reason}</TableCell>
    </TableRow>
  )
}

// The head line of a group: the company with its verdict and figures, then the number of rows in each kind of tier.
function Head({ company, texts }: { company: OverviewCompany; texts: OverviewTexts }) {
  const label = (id: string) => texts.group_labels.find((l) => l.id === id)?.label
  const figure = (id: string, value: React.ReactNode) => (
    <span>
      <span className="text-muted-foreground">{label(id)}</span> {value}
    </span>
  )
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
      <span className="num text-base font-bold">{company.ticker}</span>
      <VerdictPill verdict={company.verdict} />
      {figure('spot', <span className="num font-semibold">{company.spot}</span>)}
      {figure('buy_price', <BuyPrice company={company} />)}
      {company.spot_vs_buy
        ? figure('spot_vs_buy', <span className={cn('num', toneClasses[company.spot_vs_buy.tone])}>{company.spot_vs_buy.text}</span>)
        : null}
      {figure('next_earnings', <span className="num">{company.next_earnings}</span>)}
      {figure('best_yield', <span className="num font-semibold">{company.best_yield ?? NONE}</span>)}
      <span className="ml-auto flex flex-wrap gap-x-2 text-xs">
        {countKinds.map((kind) => (
          <span key={kind}>{figure(kind, <span className="num">{company.counts[kind]}</span>)}</span>
        ))}
      </span>
    </div>
  )
}

export function OverviewGroups({
  overview,
  market,
  view,
  onChange,
}: {
  overview: Overview
  market?: 'us' | 'jp'
  view: OverviewView
  onChange: (view: OverviewView) => void
}) {
  const { texts } = overview
  const groups = overview.groups.flatMap((group) => {
    const rows = shownRows(group, view)
    return rows.length > 0 ? [{ group, rows }] : []
  })
  return (
    <section data-overview-groups className="min-w-0 space-y-2">
      <h2 className="text-xl font-semibold">{texts.contracts_title}</h2>
      <OverviewControls texts={texts} view={view} onChange={onChange} />
      <p className="text-xs text-muted-foreground">{texts.contracts_note}</p>
      <Card>
        <CardContent>
          <Table>
            <TableHeader>
              <TableRow>
                {texts.columns.map((column) => (
                  <TableHead key={column.id} className={cn(!leftColumns.has(column.id) && 'text-right')}>
                    {column.label}
                  </TableHead>
                ))}
              </TableRow>
            </TableHeader>
            {groups.map(({ group, rows }) => {
              const company = overview.companies.find((c) => c.key === group.key)
              return (
                <TableBody key={group.key} id={groupAnchor(market, group.key)} data-overview-group={group.key}>
                  {company ? (
                    <TableRow data-overview-head className="border-t-2 bg-muted">
                      <TableCell colSpan={texts.columns.length} className="whitespace-normal">
                        <Head company={company} texts={texts} />
                      </TableCell>
                    </TableRow>
                  ) : null}
                  {rows.map((row) => (
                    <Row key={row.id} row={row} texts={texts} />
                  ))}
                </TableBody>
              )
            })}
          </Table>
        </CardContent>
      </Card>
    </section>
  )
}
