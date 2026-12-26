// The state of the retry buttons. An item asked for stays queued while the payload still lists it, until the payload
// counts one more attempt than it had: it ran, failed and can be asked for again.
import { useState } from 'react'
import { requestRefetch } from '@/shell/refetch'
import { postRetry } from '@/shell/retry'
import type { Payload } from '@/types/data_health_page'
import type { Item } from './CompletionItems'

type Completion = NonNullable<Payload['completion']>
type Form = NonNullable<Payload['form']>

export const itemKey = (it: Item) => `${it.job}|${it.subject}|${it.day}`

// The key of the failure of a retry of all; no item has it.
const ALL = 'all'

// The queued items by key, each with the fewest attempts seen since it was asked for.
type Queued = ReadonlyMap<string, number>

function carried(queued: Queued, completion: Completion): Queued {
  const next = new Map<string, number>()
  for (const it of completion.categories.flatMap((c) => c.open)) {
    const low = queued.get(itemKey(it))
    if (low !== undefined && it.attempts <= low) next.set(itemKey(it), it.attempts)
  }
  return next
}

export function useRetries(form: Form | null, completion: Completion) {
  const [shown, setShown] = useState(completion)
  const [queued, setQueued] = useState<Queued>(new Map())
  const [failures, setFailures] = useState<ReadonlyMap<string, string>>(new Map())
  if (shown !== completion) {
    setShown(completion)
    setQueued(carried(queued, completion))
  }

  // Queues the items, posts, and gives them back with the reason when the post fails.
  async function send(at: string, items: Item[], fields: Record<string, string>) {
    if (!form) return
    setFailures((was) => new Map([...was].filter(([key]) => key !== at)))
    setQueued((was) => new Map([...was, ...items.map((it) => [itemKey(it), it.attempts] as const)]))
    try {
      await postRetry(form.post_path, { ...fields, expires: form.expires, mac: form.mac })
    } catch (err) {
      const asked = new Set(items.map(itemKey))
      setQueued((was) => new Map([...was].filter(([key]) => !asked.has(key))))
      setFailures((was) => new Map(was).set(at, err instanceof Error ? err.message : '提交失败'))
      return
    }
    requestRefetch()
  }

  const retry = (it: Item) =>
    send(itemKey(it), [it], { action: 'retry', job: it.job, subject: it.subject, day: it.day })

  const retryable = completion.categories.flatMap((c) => c.open).filter((it) => it.retryable)
  const waiting = retryable.filter((it) => !queued.has(itemKey(it)))
  const retryAll = () => send(ALL, waiting, { action: 'retry_all' })

  return {
    isQueued: (it: Item) => queued.has(itemKey(it)),
    retry,
    retryAll,
    failureOf: (it: Item) => failures.get(itemKey(it)),
    failureOfAll: failures.get(ALL),
    // A page without the owner's form cannot post.
    enabled: form !== null,
    // The retryable items not asked for yet, and whether there is any retryable item at all.
    waiting: form ? waiting.length : 0,
    offered: form !== null && retryable.length > 0,
  }
}

export type Retries = ReturnType<typeof useRetries>
