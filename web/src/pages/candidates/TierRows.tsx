// One tier's rows: a seven-column table per tier, one accordion item per row for the expansion, and the grey
// groups as closed accordions. Every text is a payload field; nothing is computed, sorted or filtered here.
// A row's badges and fields are indexes into the badge_defs and field_defs of its TierView (page v2); they are
// looked up there, the only data step.
import { Check, ChevronRight, Minus, TriangleAlert } from 'lucide-react'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { Badge } from '@/components/ui/badge'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import type {
  Contract,
  RowField,
  Tier,
  TierColumn,
  TierPair as Pair,
  TierRow,
  TierView,
} from '@/generated/option_candidates_page.v2'

// The two dictionaries of a TierView that a row's indexes point into.
export type Defs = Pick<TierView, 'badge_defs' | 'field_defs'>

const icons = { check: Check, alert: TriangleAlert, minus: Minus }
const borders: Record<string, string> = { fits: 'border-l-success', check: 'border-l-warn', wide_spread_limit: 'border-l-warn' }
const tones = { warn: 'warn', info: 'secondary', none: 'outline' } as const
const titleTones: Record<string, string> = { fits: 'text-success', check: 'text-warn' }
const wordVariants: Record<string, 'success' | 'warn' | 'outline'> = { fits: 'success', check: 'warn', wide_spread_limit: 'warn' }
const widths = ['w-10', 'w-28', 'w-56', 'w-64', 'w-32', 'w-36', 'sm:min-w-64']
const numeric = new Set(['margin', 'below_spot', 'premium'])
// The fit layout: a wrapping flex row below lg (badges on their own line), one line from lg up; no fixed widths.
const fitCells: Record<string, string> = {
  arrow: 'min-w-0 shrink-0 lg:basis-10',
  tier: 'min-w-0 shrink-0 lg:basis-28',
  contract: 'min-w-0 flex-1 basis-40 lg:basis-56',
  margin: 'min-w-0 flex-1 basis-1/4 lg:basis-28',
  below_spot: 'min-w-0 flex-1 basis-1/4 lg:basis-28',
  premium: 'min-w-0 flex-1 basis-1/4 lg:basis-32',
  badges: 'min-w-0 basis-full lg:flex-1 lg:basis-0',
}
const fitRow = 'flex min-w-0 flex-wrap items-start gap-x-2 border-l-4 px-2 py-2 lg:flex-nowrap'

export function Hint({ text, children }: { text: string | null; children: React.ReactNode }) {
  if (text === null) return <>{children}</>
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span data-hint={text} tabIndex={0} className="cursor-help underline decoration-dotted underline-offset-2">
          {children}
        </span>
      </TooltipTrigger>
      <TooltipContent>{text}</TooltipContent>
    </Tooltip>
  )
}

export function Badges({ ids, defs }: { ids: number[] | undefined; defs: Defs }) {
  const items = (ids ?? []).flatMap((i) => defs.badge_defs[i] ?? [])
  return (
    <>
      {items.map((b) => (
        <Hint key={b.code} text={b.gloss}>
          <Badge variant={tones[b.tone]} data-badge={b.code} className="h-auto whitespace-normal">
            {b.label}
          </Badge>
        </Hint>
      ))}
    </>
  )
}

function PairBody({ pair, wrap }: { pair: Pair; wrap?: boolean }) {
  return pair.gap ? (
    <span className="text-right text-muted-foreground">{pair.gap.text}</span>
  ) : (
    <>
      <div className="num text-right">{pair.main}</div>
      {typeof pair.sub === 'string' ? (
        <div className={cn('num text-right text-xs text-muted-foreground', wrap ? 'whitespace-normal' : 'sm:whitespace-nowrap')}>{pair.sub}</div>
      ) : null}
    </>
  )
}

function PairCell({ id, pair }: { id: string; pair: Pair }) {
  return (
    <TableCell data-cell={id} className="text-right align-top max-sm:order-4 max-sm:basis-1/3 max-sm:whitespace-normal">
      <PairBody pair={pair} />
    </TableCell>
  )
}

function TierTitle({ tier }: { tier: Tier }) {
  return (
    <>
      <TierIcon tier={tier} />
      {tier.collapsed ? <Badge variant="outline">{tier.word}</Badge> : null}
      <span>{tier.title}</span>
    </>
  )
}

export function TierIcon({ tier }: { tier: Pick<Tier, 'icon' | 'word'> }) {
  const Icon = icons[tier.icon]
  return <Icon aria-label={tier.word} role="img" data-icon={tier.icon} className="size-4" />
}

// A RowField is [def, value] or [def, value, gap, badges]; def names its id, label and hint in field_defs.
export function FieldItem({ field, defs }: { field: RowField; defs: Defs }) {
  const def = defs.field_defs[field[0]]
  if (!def) return null
  const gap = field.length === 4 ? field[2] : null
  return (
    <div data-field={def.id} className="min-w-0">
      <div data-field-label className="text-xs text-muted-foreground">
        <Hint text={def.hint}>{def.label}</Hint>
      </div>
      <div className="flex flex-wrap items-center gap-1">
        {gap ? <span className="text-muted-foreground">{gap.text}</span> : <span>{field[1]}</span>}
        <Badges ids={field.length === 4 ? field[3] : undefined} defs={defs} />
      </div>
    </div>
  )
}

function TierColgroup() {
  return (
    <colgroup>
      {widths.map((w) => (
        <col key={w} className={w} />
      ))}
    </colgroup>
  )
}

function ColLabel({ c, first }: { c: TierColumn; first: boolean }) {
  return (
    <>
      {first ? <span className="sr-only">{c.label}</span> : c.label}
      {c.hint ? (
        <span data-col-subtitle className="block text-xs font-normal whitespace-normal text-muted-foreground">
          {c.hint}
        </span>
      ) : null}
    </>
  )
}

export function TierHead({ columns, fit }: { columns: TierColumn[]; fit?: boolean }) {
  if (fit) {
    return (
      <div className={cn(fitRow, 'border-l-transparent text-sm font-medium text-muted-foreground')} data-col-head>
        {columns.map((c, i) => (
          <div key={c.id} data-col={c.id} className={cn(fitCells[c.id], numeric.has(c.id) && 'text-right')}>
            <ColLabel c={c} first={i === 0} />
          </div>
        ))}
      </div>
    )
  }
  return (
    <Table className="table-fixed">
      <TierColgroup />
      <TableHeader>
        <TableRow>
          {columns.map((c, i) => (
            <TableHead key={c.id} data-col={c.id} className={cn(i === columns.length - 1 && 'min-w-64', numeric.has(c.id) && 'text-right')}>
              {i === 0 ? <span className="sr-only">{c.label}</span> : c.label}
              {c.hint ? (
                <span data-col-subtitle className="block text-xs font-normal whitespace-normal text-muted-foreground">
                  {c.hint}
                </span>
              ) : null}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
    </Table>
  )
}

// A row's own tier (the by_company layout) wins over the tier section it sits in.
const ownIcons = { fits: 'check', check: 'alert', wide_spread_limit: 'alert' } as const

// The cells of a drawn row; a row the layout draws always carries them (page v2, TierRow).
type Cells = { contract: Contract; margin: Pair; below_spot: Pair; premium: Pair }

function cellsOf(row: TierRow): Cells | null {
  const { contract, margin, below_spot, premium } = row
  return contract && margin && below_spot && premium ? { contract, margin, below_spot, premium } : null
}

type Mark = Pick<Tier, 'id' | 'icon' | 'word'>

function FitRow({ row, cells, mark, defs }: { row: TierRow; cells: Cells; mark: Mark; defs: Defs }) {
  return (
    <div data-fit-row className={cn(fitRow, borders[mark.id] ?? 'border-l-muted')}>
      <div className={fitCells.arrow}>
        <AccordionTrigger
          data-arrow
          aria-label={cells.contract.name}
          className="w-fit flex-none p-1 no-underline **:data-[slot=accordion-trigger-icon]:hidden!"
        >
          <ChevronRight className="size-4 transition-transform group-aria-expanded/accordion-trigger:rotate-90" />
        </AccordionTrigger>
      </div>
      <div className={fitCells.tier}>
        <Badge variant={wordVariants[mark.id] ?? 'outline'} className="gap-1">
          <TierIcon tier={mark} />
          {mark.word}
        </Badge>
      </div>
      <div data-cell="contract" className={fitCells.contract}>
        <div className="font-medium">{cells.contract.name}</div>
        <div className="num text-xs text-muted-foreground">
          {cells.contract.strike} {cells.contract.expiry} {cells.contract.dte}
        </div>
      </div>
      {(['margin', 'below_spot', 'premium'] as const).map((id) => (
        <div key={id} data-cell={id} className={cn(fitCells[id], 'text-right')}>
          <PairBody pair={cells[id]} wrap />
        </div>
      ))}
      <div data-cell="badges" className={fitCells.badges}>
        <div className="flex flex-wrap gap-1">
          <Badges ids={row.badges} defs={defs} />
          <Badges ids={row.notes} defs={defs} />
        </div>
      </div>
    </div>
  )
}

export function DataRow({ tier, row, defs, fit }: { tier: Tier | null; row: TierRow; defs: Defs; fit?: boolean }) {
  const own = row.tier
  const mark = own ? { id: own.id, word: own.word, icon: ownIcons[own.id] } : tier
  const cells = cellsOf(row)
  if (!mark || !cells) return null
  const wide = !own && tier !== null && tier.collapsed
  return (
    <Accordion type="single" collapsible data-row={row.id}>
      <AccordionItem value={row.id}>
        {fit ? (
          <FitRow row={row} cells={cells} mark={mark} defs={defs} />
        ) : (
        <Table className="table-fixed max-sm:block">
          <TierColgroup />
          <TableBody className="max-sm:block">
            <TableRow className={cn('border-l-4 max-sm:flex max-sm:flex-wrap', borders[mark.id] ?? 'border-l-muted')}>
              <TableCell className="align-top max-sm:order-1 max-sm:w-10">
                <AccordionTrigger
                  data-arrow
                  aria-label={cells.contract.name}
                  className="w-fit flex-none p-1 no-underline **:data-[slot=accordion-trigger-icon]:hidden!"
                >
                  <ChevronRight className="size-4 transition-transform group-aria-expanded/accordion-trigger:rotate-90" />
                </AccordionTrigger>
              </TableCell>
              <TableCell className="align-top max-sm:order-2">
                <Badge variant={wordVariants[mark.id] ?? 'outline'} className="gap-1">
                  <TierIcon tier={mark} />
                  {mark.word}
                </Badge>
              </TableCell>
              <TableCell data-cell="contract" className="align-top max-sm:order-3 max-sm:min-w-0 max-sm:flex-1 max-sm:whitespace-normal">
                <div className="font-medium">{cells.contract.name}</div>
                <div className="num text-xs text-muted-foreground">
                  {cells.contract.strike} {cells.contract.expiry} {cells.contract.dte}
                </div>
              </TableCell>
              <PairCell id="margin" pair={cells.margin} />
              <PairCell id="below_spot" pair={cells.below_spot} />
              <PairCell id="premium" pair={cells.premium} />
              <TableCell data-cell="badges" className="align-top sm:min-w-64 max-sm:order-5 max-sm:basis-full">
                <div className="flex flex-wrap gap-1">
                  <Badges ids={row.badges} defs={defs} />
                  <Badges ids={row.notes} defs={defs} />
                </div>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        )}
        <AccordionContent data-expand>
          {wide ? (
            <p data-line className="p-3 text-sm">
              {row.line}
            </p>
          ) : (
            <div className="grid gap-3 p-3 sm:grid-cols-2 lg:grid-cols-3">
              {(row.fields ?? []).map((f) => (
                <FieldItem key={f[0]} field={f} defs={defs} />
              ))}
            </div>
          )}
        </AccordionContent>
      </AccordionItem>
    </Accordion>
  )
}

// One folded line per entry of tier.companies ("AAPL 125"); the rows named by its row_ids open under it.
function CompanyLines({ tier, defs }: { tier: Tier; defs: Defs }) {
  return (
    <div className="space-y-1">
      {(tier.companies ?? []).map((co) => (
        <Accordion key={co.company} type="single" collapsible data-tier-company={co.company}>
          <AccordionItem value={co.company}>
            <AccordionTrigger>
              <span className="flex items-center gap-2">
                <span>{co.company}</span>
                <Badge variant="outline" data-company-count>
                  {co.count}
                </Badge>
              </span>
            </AccordionTrigger>
            <AccordionContent>
              {co.row_ids.map((id) => {
                const row = tier.rows.find((r) => r.id === id)
                return row ? <DataRow key={id} tier={tier} row={row} defs={defs} /> : null
              })}
            </AccordionContent>
          </AccordionItem>
        </Accordion>
      ))}
    </div>
  )
}

function TierTable({ tier, columns, defs }: { tier: Tier; columns: TierColumn[]; defs: Defs }) {
  if (tier.rows.length === 0) return null
  if (tier.companies && tier.companies.length > 0) {
    return (
      <div className="overflow-x-auto">
        <div className="sm:min-w-264">
          <div className="max-sm:hidden">
            <TierHead columns={columns} />
          </div>
          <CompanyLines tier={tier} defs={defs} />
        </div>
      </div>
    )
  }
  return (
    <div className="overflow-x-auto">
      <div className="sm:min-w-264">
        <div className="max-sm:hidden">
          <TierHead columns={columns} />
        </div>
        {tier.rows.map((row) => (
          <DataRow key={row.id} tier={tier} row={row} defs={defs} />
        ))}
      </div>
    </div>
  )
}

function GreyGroup({ tier, columns, defs }: { tier: Tier; columns: TierColumn[]; defs: Defs }) {
  return (
    <Accordion type="single" collapsible data-tier={tier.id}>
      <AccordionItem value={tier.id}>
        <AccordionTrigger className="text-muted-foreground">
          <span className="flex items-center gap-2">
            <TierTitle tier={tier} />
          </span>
        </AccordionTrigger>
        <AccordionContent>
          <p className="mb-2 text-xs text-muted-foreground">{tier.explain}</p>
          <TierTable tier={tier} columns={columns} defs={defs} />
        </AccordionContent>
      </AccordionItem>
    </Accordion>
  )
}

export function TierSection({ tier, columns, defs }: { tier: Tier; columns: TierColumn[]; defs: Defs }) {
  if (tier.collapsed) return <GreyGroup tier={tier} columns={columns} defs={defs} />
  return (
    <section data-tier={tier.id} className="min-w-0 space-y-1">
      <h3 className={cn('flex items-center gap-2 text-base font-semibold', titleTones[tier.id])}>
        <TierTitle tier={tier} />
      </h3>
      {tier.rows.length === 0 ? <p className="text-xs text-muted-foreground">{tier.explain}</p> : null}
      <TierTable tier={tier} columns={columns} defs={defs} />
    </section>
  )
}
