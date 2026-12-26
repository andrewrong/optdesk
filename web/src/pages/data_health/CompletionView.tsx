// The first screen of the data health page (R-optdesk-446): one sentence, the count of what is done and six rows.
// Every value is a field of the completion block; this file computes no figure.
import { ChevronDown, ChevronUp } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import type { Payload } from '@/types/data_health_page'
import { ACT, CompletionItems, Failure } from './CompletionItems'
import { DOT, SQUARE, WORDS } from './completionLevel'
import { type Retries, useRetries } from './useRetries'

type Completion = NonNullable<Payload['completion']>
type Category = Completion['categories'][number]

// "2026-12-24T18:55:00Z" reads as "12-24 18:55 UTC".
const shownTime = (at: string) => `${at.slice(5, 10)} ${at.slice(11, 16)}${at.endsWith('Z') ? ' UTC' : ''}`

type Props = { completion: Completion; builtAt: string; form: Payload['form'] }

export function CompletionView({ completion, builtAt, form }: Props) {
  const retries = useRetries(form, completion)
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set())
  const toggle = (key: string) =>
    setOpened((was) => {
      const next = new Set(was)
      if (!next.delete(key)) next.add(key)
      return next
    })
  return (
    <section data-completion className="space-y-5">
      <header className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
          <h1 className="text-2xl font-semibold text-balance md:text-3xl">{completion.headline}</h1>
          {retries.offered ? (
            <Button className={`${ACT} font-semibold`} disabled={retries.waiting === 0} onClick={() => void retries.retryAll()}>
              {retries.waiting > 0 ? `全部重试（${retries.waiting} 项）` : '已排队，拉完自动更新'}
            </Button>
          ) : null}
        </div>
        <Failure text={retries.failureOfAll} />
        <p className="flex flex-wrap gap-x-7 gap-y-1 text-muted-foreground">
          <span>
            完成 <b className="text-foreground">{`${completion.done} / ${completion.total}`}</b> 项
          </span>
          <span>更新于 {shownTime(builtAt)}</span>
        </p>
      </header>
      <div className="divide-y overflow-hidden rounded-xl border bg-card">
        {completion.categories.map((c) => (
          <CategoryRow key={c.key} category={c} opened={opened.has(c.key)} onToggle={() => toggle(c.key)} retries={retries} />
        ))}
      </div>
      <p className="text-sm text-muted-foreground">
        每格是一个交易日，最右是最近一天。绿色为当天齐了，黄色为补过或在等，红色为放弃。“确认没有”“还没公布”“休市”都算完成。
      </p>
      <div className="grid gap-4 md:grid-cols-2">
        <div className="rounded-xl border bg-card px-4 py-4">
          <h2 className="text-base font-semibold">今天重复拉取</h2>
          <p data-repeat-pulls className="text-2xl font-semibold">{completion.repeat_pulls} 次</p>
          <p className="text-muted-foreground">已完成又被再拉一次的次数，正常是 0。</p>
        </div>
        <div className="rounded-xl border bg-card px-4 py-4">
          <h2 className="text-base font-semibold">什么时候发 Telegram</h2>
          <p className="text-muted-foreground">
            只有红色才发：试了 4 次还不行，或 IBKR 断线。黄色会自己重试，不打扰你。
          </p>
        </div>
      </div>
    </section>
  )
}

type RowProps = { category: Category; opened: boolean; onToggle: () => void; retries: Retries }

function CategoryRow({ category: c, opened, onToggle, retries }: RowProps) {
  const Chevron = opened ? ChevronUp : ChevronDown
  return (
    <div>
      <button
        type="button"
        data-category={c.key}
        aria-expanded={opened}
        onClick={onToggle}
        className="grid min-h-15 w-full grid-cols-[0.75rem_minmax(0,1fr)_auto_1rem] items-center gap-x-3 gap-y-1 px-4 py-3 text-left hover:bg-accent md:grid-cols-[0.875rem_minmax(0,9.5rem)_7rem_11rem_minmax(0,1fr)_1rem] md:gap-x-4"
      >
        <span aria-hidden className={`size-2.5 rounded-full ${DOT[c.level]}`} />
        <strong className="text-lg">{c.name}</strong>
        <span className="text-xl font-semibold">
          {c.done} <small className="text-base font-normal text-muted-foreground">/ {c.total}</small>
        </span>
        <span aria-hidden className="col-span-2 col-start-2 row-start-3 flex gap-0.75 md:col-span-1 md:col-start-auto md:row-start-auto">
          {c.days.map((d) => (
            <i key={d.day} data-day={d.day} data-level={d.level} title={d.day} className={`h-5 w-3.25 rounded-xs ${SQUARE[d.level]}`} />
          ))}
        </span>
        <span className={`col-span-2 col-start-2 row-start-2 md:col-span-1 md:col-start-auto md:row-start-auto ${WORDS[c.level]}`}>
          {c.note}
        </span>
        <Chevron aria-hidden className="col-start-4 row-start-1 size-4 text-muted-foreground md:col-start-auto md:row-start-auto" />
      </button>
      {opened ? (
        <div className="border-t bg-background px-4 py-4 md:pl-12">
          <CompletionItems items={c.open} retries={retries} />
        </div>
      ) : null}
    </div>
  )
}
