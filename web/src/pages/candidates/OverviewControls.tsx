// The controls of the overview's contract table and the bounds of the screen range. Every word is a payload field.
import { Button } from '@/components/ui/button'
import type { OverviewView } from '@/pages/candidates/overviewView'
import type { OverviewOrders, OverviewTexts } from '@/generated/option_candidates_page.v2'

const sortIds: Record<string, keyof OverviewOrders> = { yield: 'yield', margin: 'margin', below_spot: 'below_spot' }

export function Chip({ pressed, onClick, children }: { pressed: boolean; onClick: () => void; children: string }) {
  return (
    <Button
      type="button"
      size="xs"
      variant={pressed ? 'default' : 'outline'}
      className="rounded-pill"
      aria-pressed={pressed}
      onClick={onClick}
    >
      {children}
    </Button>
  )
}

export function OverviewControls({
  texts,
  view,
  onChange,
}: {
  texts: OverviewTexts
  view: OverviewView
  onChange: (view: OverviewView) => void
}) {
  return (
    <div data-overview-controls className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="inline-flex gap-1 rounded-pill border border-primary p-0.5">
          <Chip pressed={!view.all} onClick={() => onChange({ ...view, all: false })}>
            {texts.scope_labels.in_range}
          </Chip>
          <Chip pressed={view.all} onClick={() => onChange({ ...view, all: true })}>
            {texts.scope_labels.all}
          </Chip>
        </span>
        <span className="text-xs text-muted-foreground">{texts.tier_label}</span>
        {texts.tier_filters.map((filter) => (
          <Chip key={filter.id} pressed={view.tier === filter.id} onClick={() => onChange({ ...view, tier: filter.id })}>
            {filter.label}
          </Chip>
        ))}
        {texts.flag_filters.map((filter) => {
          const on = view.flags.includes(filter.id)
          const flags = on ? view.flags.filter((id) => id !== filter.id) : [...view.flags, filter.id]
          return (
            <Chip key={filter.id} pressed={on} onClick={() => onChange({ ...view, flags })}>
              {filter.label}
            </Chip>
          )
        })}
        <span className="text-xs text-muted-foreground">{texts.sort_label}</span>
        {texts.sorts.map((sort) => {
          const id = sortIds[sort.id]
          return id ? (
            <Chip key={id} pressed={view.sort === id} onClick={() => onChange({ ...view, sort: id })}>
              {sort.label}
            </Chip>
          ) : null
        })}
      </div>
      {texts.range.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <span className="text-muted-foreground">{texts.range_title}</span>
          {texts.range.map((bound) => (
            <span key={bound.label} className="rounded-sm bg-muted px-2 py-0.5">
              {bound.label} {bound.value}
            </span>
          ))}
        </div>
      ) : null}
    </div>
  )
}
