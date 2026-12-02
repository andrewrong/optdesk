// The option-open block of the data health page (docs/design/option-open-gap-jp.md#Same-morning-visibility, Decision
// 11): the rows are the producer's, in the producer's order; the view ranks nothing, sums nothing and formats nothing.
import type { ComponentProps } from 'react'
import { DataTable, type Column } from '@/components/data-table/data-table'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { Payload } from '@/types/data_health_page'

type Block = NonNullable<Payload['option_open']>
type OptionOpenRow = Block['rows'][number]
type TableRow = ComponentProps<typeof DataTable>['rows'][number]

const COLUMNS: Column[] = [
  { id: 'dataset', label: '数据集' },
  { id: 'key', label: '键' },
  { id: 'market', label: '市场' },
  { id: 'status', label: '状态' },
  { id: 'error_code', label: '错误码' },
  { id: 'reason_code', label: '原因码' },
  { id: 'returned_n', label: '返回数', align: 'right' },
  { id: 'usable_n', label: '可用数', align: 'right' },
  { id: 'detail', label: '详情', wrap: true },
]

// A null text is shown empty; the producer's words are not replaced.
const cell = (text: string | null, badge = false) => ({ text: text ?? '', badge: badge && text !== null })

const toTableRow = (row: OptionOpenRow): TableRow => ({
  dataset: cell(row.dataset),
  key: cell(row.key),
  market: cell(row.market),
  status: cell(row.status, true),
  error_code: cell(row.error_code),
  reason_code: cell(row.reason_code, true),
  returned_n: cell(`${row.returned_n}`),
  usable_n: cell(`${row.usable_n}`),
  detail: cell(row.detail),
})

export function OptionOpenBlock({ block }: { block: Block }) {
  return (
    <Card data-option-open>
      <CardHeader>
        <CardTitle>{block.title}</CardTitle>
        {block.notes.map((n, i) => (
          <p key={`${i}-${n}`} className="text-sm text-muted-foreground">
            {n}
          </p>
        ))}
      </CardHeader>
      <CardContent>
        <DataTable columns={COLUMNS} rows={block.rows.map(toTableRow)} />
      </CardContent>
    </Card>
  )
}
