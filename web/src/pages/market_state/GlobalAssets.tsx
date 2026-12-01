// The global assets block: one row per asset with the producer's one-day and five-day texts, or the gap text.
// Every text is the payload's; nothing is parsed or computed.
import { Table, TableBody, TableCell, TableRow } from '@/components/ui/table'
import type { GlobalAssets as Block } from '@/generated/market_state_page.v2'

export function GlobalAssets({ block }: { block: Block }) {
  return (
    <section aria-label={block.title} data-global-assets>
      <h2 className="mb-2 text-lg font-medium">{block.title}</h2>
      <p className="mb-2 text-sm text-muted-foreground">{block.day_text}</p>
      <Table>
        <TableBody>
          {block.rows.map((row) => (
            <TableRow key={row.symbol} data-global-asset={row.symbol}>
              <TableCell className="font-medium">{row.label}</TableCell>
              <TableCell className="text-sm text-muted-foreground">{row.symbol}</TableCell>
              <TableCell data-cell="day" data-kind={row.day.kind}>{row.day.text}</TableCell>
              <TableCell data-cell="five_day" data-kind={row.five_day.kind}>{row.five_day.text}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </section>
  )
}
