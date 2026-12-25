// The today page payload: the generated v1 type of contracts/schemas/page.today_page.v1.json. The check of a payload
// is the shared placeholder plus a refusal of an unknown field, until the generated validators land.
import type { TodayPage } from '@/generated/today_page.v1'
import { arr, obj, strictValidate } from './strict_keys.ts'

export const SUPPORTED_VERSIONS = [1] as const
export type Payload = TodayPage

const fields = (...names: string[]) => obj(Object.fromEntries(names.map((n) => [n, null])))
const link = fields('label', 'path')
const head = { title: null, sentence: null, reason: null }

export const validate = strictValidate<Payload>(
  SUPPORTED_VERSIONS,
  obj({
    schema: null,
    schema_version: null,
    run_id: null,
    built_at: null,
    title: null,
    date_text: null,
    summary: obj({ sentence: null, cards: arr(fields('key', 'label', 'value', 'note', 'tone')) }),
    macro: obj({
      environment: obj({ ...head, rows: arr(fields('key', 'label', 'value', 'change', 'effect', 'text')), link }),
      sectors: obj({ ...head, rows: arr(fields('name', 'text', 'up', 'width')), footnote: null }),
      trend: obj({
        ...head,
        heads: null,
        rows: arr(obj({ name: null, cells: arr(fields('title', 'band')), state: null, tone: null, near: null })),
        legend: arr(fields('band', 'text')),
        footnote: null,
        link,
      }),
    }),
    company: obj({
      changes: obj({ ...head, rows: arr(fields('key', 'name', 'move', 'tone', 'what', 'note', 'path')), footnote: null }),
      nearest: obj({ ...head, rows: arr(fields('key', 'name', 'price', 'distance', 'width')), footnote: null, link }),
    }),
    account: obj({ ...head, items: arr(fields('tag', 'tone', 'title', 'detail', 'action')), link }),
    coming: obj({ ...head, rows: arr(fields('date', 'text', 'note')) }),
    data: fields('title', 'lines'),
  }),
)
