// The option result page: read-only. Every string and figure is a field of the payload; nothing is computed here.
import { Info } from 'lucide-react'
import { DataTable, type Column } from '@/components/data-table/data-table'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Separator } from '@/components/ui/separator'
import { page } from '@/shell/page'
import { validate, type Payload } from '@/types/option_result_page'

type Section = Payload['sections'][number]
type Series = Section['months']
type ReviewTable = NonNullable<Payload['by_underlying']>

function toColumns(headers: readonly string[]): Column[] {
  return headers.map((label, i) => ({ id: `c${i}`, label, wrap: true }))
}
// The schema says a list of text rows; the generated tuple type flattens it, so each row is narrowed here.
function toRows(rows: readonly unknown[]) {
  return rows.filter(Array.isArray).map((row: unknown[]) =>
    Object.fromEntries(row.map((text, i) => [`c${i}`, { text: String(text) }])),
  )
}

function ReviewTableBlock({ table, extra }: { table: ReviewTable; extra?: readonly string[] }) {
  return (
    <div className="space-y-2">
      <h4 className="text-sm font-medium">{table.title}</h4>
      <p className="text-xs text-muted-foreground">{table.note}</p>
      <DataTable columns={toColumns(table.headers)} rows={toRows(table.rows)} />
      {extra?.map((line) => (
        <p key={line} className="text-sm">
          {line}
        </p>
      ))}
    </div>
  )
}

function ReviewBlocks({ payload }: { payload: Payload }) {
  const { win_rate: win, by_underlying: by, early_vs_hold: early, trades } = payload
  if (!win && !by && !early && !trades) return null
  return (
    <section className="space-y-4" data-review="all">
      {win ? (
        <Card data-review="win-rate">
          <CardHeader>
            <CardDescription>{win.title}</CardDescription>
            <CardTitle>{win.value}</CardTitle>
          </CardHeader>
          <CardContent className="text-xs text-muted-foreground">{win.note}</CardContent>
        </Card>
      ) : null}
      {by ? (
        <div data-review="by-underlying">
          <ReviewTableBlock table={by} />
        </div>
      ) : null}
      {early ? (
        <div data-review="early-vs-hold">
          <ReviewTableBlock table={early} extra={early.summary} />
        </div>
      ) : null}
      {trades ? (
        <details data-review="trades" className="space-y-2">
          <summary className="cursor-pointer text-sm font-medium">{trades.title}</summary>
          <ReviewTableBlock table={trades} />
        </details>
      ) : null}
    </section>
  )
}

const PAIR_COLUMNS: Column[] = [
  { id: 'label', label: '项目' },
  { id: 'value', label: '数值', wrap: true },
]
const POINT_COLUMNS: Column[] = [
  { id: 'label', label: '时点' },
  { id: 'text', label: '数字' },
]

function SeriesBlock({ series }: { series: Series }) {
  return (
    <div className="space-y-2" data-series={series.title}>
      <h4 className="text-sm font-medium">{series.title}</h4>
      {series.points.length === 0 ? (
        <p className="text-sm text-muted-foreground">{series.empty}</p>
      ) : (
        <DataTable
          columns={POINT_COLUMNS}
          rows={series.points.map((point) => ({
            label: { text: point.label, value: point.label },
            text: { text: point.text, value: point.value, tone: point.muted ? 'flat' : 'none' },
          }))}
        />
      )}
    </div>
  )
}

function SectionCard({ section }: { section: Section }) {
  return (
    <Card data-section={section.key}>
      <CardHeader>
        <CardTitle>{section.heading}</CardTitle>
        <CardDescription>{section.lead}</CardDescription>
        <Badge variant="secondary" className="w-fit h-auto whitespace-normal">
          {section.scope}
        </Badge>
      </CardHeader>
      <CardContent className="space-y-4">
        <DataTable
          columns={PAIR_COLUMNS}
          rows={section.figures.map((pair) => ({
            label: { text: pair.label },
            value: { text: pair.value },
          }))}
        />
        {section.figure_notes.map((note) => (
          <p key={note} className="text-xs text-muted-foreground">
            {note}
          </p>
        ))}
        <SeriesBlock series={section.months} />
        <SeriesBlock series={section.running} />
        <Separator />
        <SeriesBlock series={section.endings} />
        {section.assignment ? <p className="text-sm">{section.assignment}</p> : null}
        {section.protection ? <p className="text-sm">{section.protection}</p> : null}
        <Separator />
        <h4 className="text-sm font-medium">{section.books_title}</h4>
        <p className="text-xs text-muted-foreground">{section.books_note}</p>
        {section.books_lines.map((line) => (
          <p key={line} className="text-sm">
            {line}
          </p>
        ))}
      </CardContent>
    </Card>
  )
}

export function OptionResultView({ payload }: { payload: Payload }) {
  const [scopeNote, ...rest] = payload.notes
  return (
    <div className="min-w-0 space-y-6" data-page="option-result-page">
      <h1 className="text-2xl font-semibold">{payload.title}</h1>
      {scopeNote ? (
        <Alert data-scope-note>
          <AlertDescription>{scopeNote}</AlertDescription>
        </Alert>
      ) : null}
      {payload.stale ? (
        <Alert data-stale>
          <Info aria-hidden />
          <AlertDescription>{payload.stale.text}</AlertDescription>
        </Alert>
      ) : null}
      {payload.nothing ? (
        <Alert data-nothing>
          <AlertDescription>{payload.nothing}</AlertDescription>
        </Alert>
      ) : null}
      {payload.facts.length > 0 ? (
        <Card>
          <CardContent className="grid gap-2 pt-6 sm:grid-cols-2">
            {payload.facts.map((fact) => (
              <div key={fact.label}>
                <div className="text-xs text-muted-foreground">{fact.label}</div>
                <div className="text-sm">{fact.value}</div>
              </div>
            ))}
          </CardContent>
        </Card>
      ) : null}
      {payload.sections.map((section) => (
        <SectionCard key={section.key} section={section} />
      ))}
      <ReviewBlocks payload={payload} />
      {rest.length > 0 ? (
        <>
          <Separator />
          <ul className="space-y-1 text-xs text-muted-foreground">
            {rest.map((note) => (
              <li key={note}>{note}</li>
            ))}
          </ul>
        </>
      ) : null}
    </div>
  )
}

export const registration = {
  schema: 'option_result_page',
  page: page<Payload>(validate, OptionResultView),
}
