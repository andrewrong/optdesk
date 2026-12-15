// The liquidity block of the macro page (docs/design/liquidity-view.md Decision 10): every string is sent by
// Python; this file formats, parses and compares nothing, and chooses no colour from a value.
import { Info } from 'lucide-react'
import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/components/ui/accordion'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import type { MacroPageV2, MacroPageV3, MacroPageV4 } from '@/types/macro_page'

type Gap = { reason: string; text: string }

function GapText({ gap }: { gap: Gap }) {
  return (
    <span className="text-muted-foreground" data-liquidity-gap>
      {gap.text}
    </span>
  )
}

type View = Extract<MacroPageV3['liquidity'], { views: unknown }>['views'][number] & {
  headline?: string | null
  summary?: string | null
  detail?: readonly string[]
}
type TapRow = { label: string; text: string | Gap; data_day: string | null }

function Rows({ rows }: { rows: readonly TapRow[] }) {
  return (
    <ul className="space-y-1">
      {rows.map((row, i) => (
        <li key={i} className="flex flex-wrap justify-between gap-2">
          <span>{row.label}</span>
          <span>{typeof row.text === 'string' ? row.text : <GapText gap={row.text} />}</span>
          {row.data_day !== null && (
            <span className="text-xs text-muted-foreground">{row.data_day}</span>
          )}
        </li>
      ))}
    </ul>
  )
}

// One folded item: the trigger is the title, the content is the rows and an optional note; taps and the three rows share it.
function TapItem({
  value,
  label,
  rows,
  notes,
  attr,
}: {
  value: string
  label: string
  rows: readonly TapRow[]
  notes: readonly string[]
  attr: Record<string, string>
}) {
  return (
    <AccordionItem value={value} {...attr}>
      <AccordionTrigger>{label}</AccordionTrigger>
      <AccordionContent className="space-y-2">
        <Rows rows={rows} />
        {notes.map((n, i) => (
          <p key={i} className="text-xs text-muted-foreground" data-liquidity-note>
            {n}
          </p>
        ))}
      </AccordionContent>
    </AccordionItem>
  )
}

// The summary sentence of a row: the headline when the page gives one, else its main text; the ground goes small below.
function ViewLine({ v }: { v: View }) {
  const sentence = v.headline ?? v.text
  return (
    <li data-liquidity-view={v.key}>
      <div className="text-xs text-muted-foreground">{v.label}</div>
      <div>{typeof sentence === 'string' ? sentence : <GapText gap={sentence} />}</div>
      <div className="text-xs text-muted-foreground">{v.summary ?? ''}</div>
    </li>
  )
}

function Views({ views }: { views: readonly View[] }) {
  return (
    <>
      <ul className="space-y-2">
        {views.map((v) => (
          <ViewLine key={v.key} v={v} />
        ))}
      </ul>
      <Accordion type="multiple" data-liquidity-views>
        {views.map((v) => (
          <TapItem
            key={v.key}
            value={v.key}
            label={v.label}
            rows={v.rows}
            notes={v.detail ?? []}
            attr={{ 'data-liquidity-view-tap': v.key }}
          />
        ))}
      </Accordion>
    </>
  )
}

export function LiquidityBlock({
  title,
  liquidity,
}: {
  title: string
  liquidity: MacroPageV2['liquidity'] | MacroPageV3['liquidity'] | MacroPageV4['liquidity']
}) {
  return (
    <Card data-liquidity>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        {'reason' in liquidity ? null : (
          <CardDescription>{liquidity.background_text}</CardDescription>
        )}
      </CardHeader>
      <CardContent className="space-y-3">
        {'reason' in liquidity ? (
          <Alert data-liquidity-gap>
            <Info aria-hidden />
            <AlertDescription>{liquidity.text}</AlertDescription>
          </Alert>
        ) : (
          <>
            {'views' in liquidity && <Views views={liquidity.views} />}
            <ul className="space-y-2">
              {liquidity.lines.map((line) => (
                <li key={line.key} data-liquidity-line={line.key}>
                  <div className="text-xs text-muted-foreground">{line.label}</div>
                  <div>
                    {typeof line.sentence === 'string' ? (
                      line.sentence
                    ) : (
                      <GapText gap={line.sentence} />
                    )}
                  </div>
                  <div className="text-xs text-muted-foreground">{line.source_text}</div>
                </li>
              ))}
            </ul>
            <Accordion type="multiple" data-liquidity-taps>
              {liquidity.taps.map((tap) => (
                <TapItem
                  key={tap.key}
                  value={tap.key}
                  label={tap.label}
                  rows={tap.rows}
                  notes={tap.note === null ? [] : [tap.note]}
                  attr={{ 'data-liquidity-tap': tap.key }}
                />
              ))}
            </Accordion>
          </>
        )}
      </CardContent>
    </Card>
  )
}
