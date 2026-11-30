// The positions_page stale and gap cases as patches over fixtures/positions-page/ok.json.
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { withGap, withoutKeys, withStale, withValue } from '../../support/fixturePatch'

export const positionsOk = () =>
  JSON.parse(
    readFileSync(
      path.resolve(import.meta.dirname, '../../../fixtures/positions-page/ok.json'),
      'utf8',
    ),
  )

// The stale and gap payloads carry no account switcher.
export const positionsStale = () =>
  withoutKeys(
    withStale(
      positionsOk(),
      'Data is out of date: Data time 2026-10-28 09:28 (UTC+8)',
      '2026-10-28T12:00:00+08:00',
    ),
    'accounts',
  )

const pendingCell = (text: string) => ({ reason: 'missing_quote', text })

export function positionsGap() {
  let out = withGap(
    positionsOk(),
    [
      {
        reason: 'missing_quote',
        text: '† Me: AMD has no last price; day and unrealized P&L are pending.',
      },
    ],
    'partial',
  )
  out = withoutKeys(out, 'accounts')
  // The stock rows of views 0 and 2 have no quote: day, price and unrealised become gap cells.
  for (const view of [0, 2]) {
    const row = `views/${view}/stocks/rows/0`
    out = withValue(out, `${row}/day`, pendingCell('pending †'))
    out = withValue(out, `${row}/price`, pendingCell('no quote †'))
    out = withValue(out, `${row}/unrealised`, pendingCell('pending †'))
  }
  // View 0 has no readable fill.
  out = withValue(out, 'views/0/trades/rows', [])
  return withValue(out, 'views/0/trades/gap', { reason: 'missing_input', text: 'fill not readable †' })
}
