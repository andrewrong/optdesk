// The contracts of the overview, one group per company in the order of overview.groups (R-optdesk-374). A group's
// rows are drawn in the order of its orders and shown or hidden by their flags; no value is compared here.
// A row's details are those of the row with its id in tiers[].rows; a row without fields there does not open.
import { useState } from 'react'
import { ChevronRight } from 'lucide-react'
import { Card, CardContent } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { OverviewControls } from '@/pages/candidates/OverviewControls'
import { RecaptureButton } from '@/pages/candidates/Recapture'
import { BuyPrice, NONE, VerdictPill, groupAnchor, isRowClick, toneClasses } from '@/pages/candidates/overviewParts'
import { revealing, shownRows, type OverviewView } from '@/pages/candidates/overviewView'
import { Badges, FieldItem, Hint, type Defs } from '@/pages/candidates/TierRows'
import { cn } from '@/lib/utils'
import type {
  Overview,
  OverviewCompany,
  OverviewPair,
  OverviewRow,
  OverviewTexts,
  TierRow,
  TierView,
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

type DetailsProps = { detail: TierRow; defs: Defs; columns: number; stockUrl: string | null | undefined }

function Details({ detail, defs, columns, stockUrl }: DetailsProps) {
  return (
    <TableRow data-overview-detail={detail.id} className="bg-muted/30 hover:bg-muted/30">
      <TableCell colSpan={columns} className="whitespace-normal">
        {/* On a narrow screen the table scrolls sideways; the details stay within the screen. */}
        <div className="space-y-3 py-1 max-sm:sticky max-sm:left-0 max-sm:w-[calc(100vw-5rem)]">
          <div className="flex flex-wrap gap-1">
            <Badges ids={detail.badges} defs={defs} />
            <Badges ids={detail.notes} defs={defs} />
          </div>
          <div className="grid grid-cols-[repeat(auto-fill,minmax(11rem,1fr))] gap-3">
            {(detail.fields ?? []).map((field) => (
              <FieldItem key={field[0]} field={field} defs={defs} />
            ))}
          </div>
          {stockUrl ? (
            <a href={stockUrl} className="inline-block text-xs font-semibold text-primary hover:underline">
              看这只股票的全部期权
            </a>
          ) : null}
        </div>
      </TableCell>
    </TableRow>
  )
}

type RowProps = {
  row: OverviewRow
  texts: OverviewTexts
  detail: TierRow | undefined
  defs: Defs
  stockUrl: string | null | undefined
}

function Row({ row, texts, detail, defs, stockUrl }: RowProps) {
  const [open, setOpen] = useState(false)
  return (
    <>
    <TableRow
      data-overview-row={row.id}
      data-out-of-range={row.in_range ? undefined : true}
      className={cn(!row.in_range && 'bg-muted/40 text-muted-foreground', detail && 'cursor-pointer')}
      // The arrow stays the way in for the keyboard; a click on it is its own.
      onClick={(event) => {
        if (detail && isRowClick(event)) setOpen(!open)
      }}
    >
      <TableCell className="align-top">
        {detail ? (
          <button
            type="button"
            aria-expanded={open}
            aria-label={`${row.contract.strike} ${row.contract.expiry}`}
            className="mr-1 inline-flex cursor-pointer rounded-sm align-middle text-primary focus-visible:ring-2 focus-visible:ring-ring"
            onClick={() => setOpen(!open)}
          >
            <ChevronRight aria-hidden className={cn('size-4 transition-transform', open && 'rotate-90')} />
          </button>
        ) : (
          <span aria-hidden className="mr-1 inline-block size-4 align-middle" />
        )}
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
    {detail && open ? <Details detail={detail} defs={defs} columns={texts.columns.length} stockUrl={stockUrl} /> : null}
    </>
  )
}

// The head line of a group: the company with its verdict, figures and number of rows in each kind of
// tier, and whether it is shown past the filters; at the end the puts hidden for being too close to the price and the re-capture button.
function Head({
  company,
  texts,
  market,
  onUnrelax,
}: {
  company: OverviewCompany
  texts: OverviewTexts
  market?: 'us' | 'jp'
  onUnrelax: (() => void) | undefined
}) {
  const label = (id: string) => texts.group_labels.find((l) => l.id === id)?.label
  const figure = (id: string, value: React.ReactNode) => (
    <span>
      <span className="text-muted-foreground">{label(id)}</span> {value}
    </span>
  )
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
      {company.stock_url ? (
        <a href={company.stock_url} className="num text-base font-bold text-primary hover:underline">
          {company.ticker}
        </a>
      ) : (
        <span className="num text-base font-bold">{company.ticker}</span>
      )}
      <VerdictPill verdict={company.verdict} />
      <span className="inline-flex items-center gap-1">
        {figure(
          'spot',
          <Hint text={company.spot_note || null}>
            <span className="num font-semibold">{company.spot}</span>
          </Hint>,
        )}
        {company.spot_stale ? <span className="text-destructive">现价已过时</span> : null}
      </span>
      {company.quote_text
        ? figure(
            'quote',
            <span data-quote className={cn('font-semibold tabular-nums', company.quote_eod && 'text-warn')}>
              {company.quote_text}
            </span>,
          )
        : null}
      {figure('buy_price', <BuyPrice company={company} />)}
      {company.spot_vs_buy
        ? figure('spot_vs_buy', <span className={cn('num', toneClasses[company.spot_vs_buy.tone])}>{company.spot_vs_buy.text}</span>)
        : null}
      {figure('next_earnings', <span className="num">{company.next_earnings}</span>)}
      {figure('best_yield', <span className="num font-semibold">{company.best_yield ?? NONE}</span>)}
      <span className="flex flex-wrap gap-x-2 text-xs">
        {countKinds.map((kind) => (
          <span key={kind}>{figure(kind, <span className="num">{company.counts[kind]}</span>)}</span>
        ))}
      </span>
      {onUnrelax ? (
        <span data-relaxed className="inline-flex items-center gap-2 text-xs text-warn">
          已放宽显示这家
          <Button type="button" size="xs" variant="outline" onClick={onUnrelax}>
            收回
          </Button>
        </span>
      ) : null}
      <span className="ml-auto flex flex-wrap items-center gap-3">
        {company.hidden_text ? (
          <a href={company.all_url} className="text-xs font-semibold text-primary hover:underline">
            {company.hidden_text}
          </a>
        ) : null}
        {market ? <RecaptureButton market={market} symbol={company.ticker} /> : null}
      </span>
    </div>
  )
}

export function OverviewGroups({
  tiers,
  overview,
  market,
  view,
  onChange,
  highlighted,
  relaxed,
  onUnrelax,
}: {
  tiers: TierView
  overview: Overview
  market?: 'us' | 'jp'
  view: OverviewView
  onChange: (view: OverviewView) => void
  highlighted: string | undefined
  relaxed: ReadonlySet<string>
  onUnrelax: (key: string) => void
}) {
  const { texts } = overview
  const details = new Map(
    tiers.tiers.flatMap((tier) => tier.rows).flatMap((row) => (row.fields?.length ? [[row.id, row] as const] : [])),
  )
  const groups = overview.groups.flatMap((group) => {
    const own = relaxed.has(group.key) ? revealing(group, view) : undefined
    const rows = shownRows(group, own ?? view)
    return rows.length > 0 ? [{ group, rows, isRelaxed: own !== undefined }] : []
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
            {groups.map(({ group, rows, isRelaxed }) => {
              const company = overview.companies.find((c) => c.key === group.key)
              return (
                <TableBody key={group.key} id={groupAnchor(market, group.key)} data-overview-group={group.key}>
                  {company ? (
                    <TableRow
                      data-overview-head
                      data-highlight={highlighted === group.key || undefined}
                      className={cn('border-t-2 bg-muted duration-700', highlighted === group.key && 'bg-primary/20 hover:bg-primary/20')}
                    >
                      <TableCell colSpan={texts.columns.length} className="whitespace-normal">
                        <Head
                          company={company}
                          texts={texts}
                          market={market}
                          onUnrelax={isRelaxed ? () => onUnrelax(group.key) : undefined}
                        />
                      </TableCell>
                    </TableRow>
                  ) : null}
                  {rows.map((row) => (
                    <Row
                      key={row.id}
                      row={row}
                      texts={texts}
                      detail={details.get(row.id)}
                      defs={tiers}
                      stockUrl={company?.stock_url}
                    />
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
