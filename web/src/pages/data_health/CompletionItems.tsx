// The opened category of the completion block: a table of the items that are not finished, one block per item on a
// narrow screen.
import { Button } from '@/components/ui/button'
import type { Payload } from '@/types/data_health_page'
import type { Retries } from './useRetries'

export type Item = NonNullable<Payload['completion']>['categories'][number]['open'][number]

const CELL =
  'px-3 py-2 md:border-b md:align-middle max-md:block max-md:py-0.5 max-md:before:inline-block max-md:before:w-22 max-md:before:text-muted-foreground max-md:before:content-[attr(data-l)]'

export const ACT = 'h-auto min-h-11 px-3.5'

export function CompletionItems({ items, retries }: { items: Item[]; retries: Retries }) {
  if (items.length === 0) return <p className="text-muted-foreground">这一类没有没完成的项</p>
  return (
    <table className="w-full border-collapse border bg-card text-left wrap-anywhere max-md:block">
      <thead className="max-md:hidden">
        <tr className="text-sm text-muted-foreground">
          {['没完成的', '原因', '试过', '下次', '操作'].map((h) => (
            <th key={h} className="border-b px-3 py-2 font-medium">
              {h}
            </th>
          ))}
        </tr>
      </thead>
      <tbody className="max-md:block">
        {items.map((it) => (
          <tr key={`${it.job}|${it.subject}|${it.day}|${it.reason}`} className="max-md:block max-md:border-b max-md:py-2">
            <td className={CELL}>{it.name}</td>
            <td data-l="原因" className={CELL}>{it.reason}</td>
            <td data-l="试过" className={CELL}>{it.attempts} 次</td>
            <td data-l="下次" className={CELL}>{it.next_try}</td>
            <td className={CELL}>
              <Action item={it} retries={retries} />
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

// The button of an item, or the reason why there is none.
function Action({ item, retries }: { item: Item; retries: Retries }) {
  if (!item.retryable) return <span className="text-muted-foreground">{item.why_not}</span>
  if (!retries.enabled) return null
  const queued = retries.isQueued(item)
  const failure = retries.failureOf(item)
  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <Button variant="outline" className={`${ACT} bg-card`} disabled={queued} onClick={() => void retries.retry(item)}>
        {queued ? '已排队' : '现在再试'}
      </Button>
      <Failure text={failure} />
    </span>
  )
}

export function Failure({ text }: { text: string | undefined }) {
  if (text === undefined) return null
  return (
    <span role="alert" className="text-down">
      {text}
    </span>
  )
}
