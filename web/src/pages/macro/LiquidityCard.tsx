// The summary card of the liquidity page on the macro page: the state word and the one-line verdict are sent by
// Python (liquidity_card); the card is a link to its href and computes nothing.
import { ChevronRight } from 'lucide-react'
import type { MacroPageV4 } from '@/types/macro_page'

type Card = NonNullable<MacroPageV4['liquidity_card']>

export function LiquidityCard({ card }: { card: Card }) {
  return (
    <a
      href={card.href}
      data-liquidity-card
      className="flex items-center gap-4 rounded-lg border bg-card p-4 text-card-foreground hover:bg-accent"
    >
      <span className="rounded-full border px-3 py-1 text-sm font-medium">{card.state_word}</span>
      <span className="min-w-0 flex-1 text-sm">{card.headline}</span>
      <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground" />
    </a>
  )
}
