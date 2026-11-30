// The option_page stale and gap cases as patches over fixtures/option-page/bad-version.json (the two differ from
// ok.json in the candidate columns and the chain, so the closest kept file is the base) with schema_version set back to 1.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { withGap, withStale, withValue, withValues, withVersion } from '../../support/fixturePatch'

const read = (name: string) =>
  JSON.parse(
    readFileSync(path.resolve(import.meta.dirname, '../../../fixtures/option-page', name), 'utf8'),
  )

export const optionOk = () => read('ok.json')
const optionBase = () => withVersion(read('bad-version.json'), 1)

export const optionStale = () => {
  const out = withStale(
    optionBase(),
    'Data is stale: data time 2026-10-28 09:28 (UTC+8)',
    '2026-10-28T12:30:00+08:00',
  )
  return withValue(out, 'stale/stale_after', '2026-10-28T09:58:00+08:00')
}

export function optionGap() {
  const base = optionBase()
  const out = withGap(base, [
    ...base.gaps,
    { reason: 'missing_quote', text: 'AAA 11/28 strike $46 n/a Mid' },
  ])
  // The Mid of the 11/28 expiry at strike $46 has no quote.
  return withValues(out, {
    'markets/0/chain/table/rows/1/cells/3/cell': { reason: 'missing_quote', text: 'n/a' },
  })
}
