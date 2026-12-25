// The company page payload: the generated v1 type of contracts/schemas/page.company_page.v1.json. The check of a payload
// is the shared placeholder plus a refusal of an unknown field, until the generated validators land.
import type { CompanyPage } from '@/generated/company_page.v1'
import { arr, obj, strictValidate } from './strict_keys.ts'

export const SUPPORTED_VERSIONS = [1] as const
export type Payload = CompanyPage

const fields = (...names: string[]) => obj(Object.fromEntries(names.map((n) => [n, null])))
const link = fields('label', 'path')
const mark = fields('label', 'left')

export const validate = strictValidate<Payload>(
  SUPPORTED_VERSIONS,
  obj({
    schema: null,
    schema_version: null,
    run_id: null,
    built_at: null,
    company: fields('key', 'symbol', 'name', 'currency'),
    choices: arr(fields('key', 'label', 'path')),
    header: fields('title', 'price_text'),
    summary: obj({
      tags: arr(fields('text', 'tone')),
      sentence: null,
      cards: arr(fields('key', 'label', 'value', 'note')),
    }),
    health: obj({
      title: null,
      sentence: null,
      reason: null,
      aspects: arr(
        obj({
          key: null,
          name: null,
          segments: null,
          count_text: null,
          summary: null,
          items: arr(fields('key', 'state', 'label', 'text')),
        }),
      ),
      footnote: null,
    }),
    price: obj({
      title: null,
      sentence: null,
      reason: null,
      chart: obj({ aria: null, zones: arr(fields('key', 'label', 'range', 'left', 'right')), heavy: mark, close: mark }),
      footnote: null,
      link,
    }),
    cash: obj({
      title: null,
      sentence: null,
      reason: null,
      rows: arr(fields('key', 'name', 'note', 'value', 'width')),
      footnote: null,
      note: null,
    }),
    quarters: obj({
      title: null,
      sentence: null,
      reason: null,
      bars: arr(fields('label', 'revenue_text', 'revenue_height', 'income_text', 'income_height', 'latest')),
      footnote: null,
      link,
    }),
    position: obj({
      title: null,
      sentence: null,
      reason: null,
      bars: arr(fields('key', 'label', 'text', 'stock', 'added')),
      footnote: null,
      notes: null,
    }),
    puts: obj({
      title: null,
      sentence: null,
      reason: null,
      columns: null,
      rows: arr(fields('contract', 'mark', 'premium', 'yield', 'below', 'zone', 'tone')),
      footnote: null,
      link,
    }),
    sources: obj({ title: null, lines: null, link }),
    gaps: arr(fields('kind', 'reason', 'text')),
  }),
)
