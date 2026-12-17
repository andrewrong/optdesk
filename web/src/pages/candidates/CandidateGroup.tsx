// One group of the option candidates page: the gap cause once and no table, or the main table with the folded
// blocked-and-unknown table below it. Every text is a payload field; nothing is compared, summed, sorted or formatted.
import { Info, TriangleAlert } from 'lucide-react'
import { DataTable, type Cell, type Column } from '@/components/data-table/data-table'
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { NameOutcomes } from '@/pages/candidates/NameOutcomes'
import { ReasonList } from '@/pages/candidates/ReasonList'
import type { Payload } from '@/types/option_candidates_page'

type Group = Payload['groups'][number]
type PayloadTable = NonNullable<Group['main']>

// A value cell goes to the data-table as sent: its badges (such as `Stale`) ride on the note line of the cell.
function GroupTable({ table, name }: { table: PayloadTable; name: string }) {
  const columns: Column[] = table.columns.map(({ id, label, align, hint }) => ({ id, label, align, hint }))
  const rows = table.rows.map((row) =>
    Object.fromEntries(
      Object.entries(row.cells).map(([id, cell]) => [
        id,
        'badges' in cell
          ? { text: cell.text, value: cell.value, tone: cell.tone, note: cell.badges.join(' · ') || null }
          : (cell as Cell),
      ]),
    ),
  )
  return (
    <div className="min-w-0" data-table={name}>
      <DataTable columns={columns} rows={rows} />
    </div>
  )
}

export function CandidateGroup({ group, staleText }: { group: Group; staleText: string | null }) {
  const summary = group.other_summary
  return (
    <div className="min-w-0 space-y-3" data-group={group.kind}>
      {group.stale && staleText ? (
        <Alert variant="destructive" data-group-stale>
          <TriangleAlert aria-hidden />
          <AlertDescription>{staleText}</AlertDescription>
        </Alert>
      ) : null}
      {group.currency ? (
        <Badge variant="secondary" data-group-currency>
          {group.currency}
        </Badge>
      ) : null}
      {group.note ? (
        <p className="text-sm text-muted-foreground" data-group-note>
          {group.note}
        </p>
      ) : null}
      {group.limit_counts && group.limit_counts.length > 0 ? (
        <ul className="flex flex-wrap gap-2 text-sm" data-limit-counts>
          {group.limit_counts.map((item) => (
            <li key={item.limit} data-limit-count={item.limit}>
              <span>{item.text}</span> <Badge variant="outline">{item.count}</Badge>
            </li>
          ))}
        </ul>
      ) : null}
      {group.name_outcomes && group.name_outcomes.length > 0 ? <NameOutcomes outcomes={group.name_outcomes} /> : null}
      {group.gap ? (
        <Alert data-group-gap={group.gap.reason}>
          <Info aria-hidden />
          <AlertDescription>{group.gap.text}</AlertDescription>
        </Alert>
      ) : null}
      {group.main ? <GroupTable table={group.main} name="main" /> : null}
      {group.other || group.other_summary ? (
        <Accordion type="single" collapsible data-other>
          <AccordionItem value="other">
            <AccordionTrigger>
              {summary
                ? `未通过 / 未确认 ${summary.total}${summary.reasons.length > 0 ? ' · ' + summary.reasons.map((r) => `${r.text} ${r.count}`).join(' · ') : ''}`
                : `Not passed / unconfirmed (${group.other?.rows.length ?? 0})`}
            </AccordionTrigger>
            <AccordionContent className="space-y-3">
              {group.other ? <GroupTable table={group.other} name="other" /> : null}
              {group.other ? <ReasonList table={group.other} /> : null}
              {summary ? <p data-other-note>{summary.note}</p> : null}
            </AccordionContent>
          </AccordionItem>
        </Accordion>
      ) : null}
    </div>
  )
}
