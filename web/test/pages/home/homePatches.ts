// The stale / gap / bad-version cases of the three home cards as patches over their ok fixtures (held-v2, household-v2,
// macro-v2). Each helper returns a new deep copy; the ok fixture itself is not touched.
import { withValue, withValues, withVersion } from '../../support/fixturePatch'
import { ok as heldOk } from './held-v2/fixtures/ok'
import { ok as householdOk } from './household-v2/fixtures/ok'
import { ok as macroOk } from './macro-v2/fixtures/ok'
import { ok as homeOk } from './home-v2/fixtures/ok'

const noPrevious = { reason: 'no_data', text: 'Previous: no data yet' }
const heldNote = 'Earnings date shows the date only: pre-market and after-hours times have no data source yet.'
const householdUsd = 'USD' // the net-worth caption without the household / daughter split

// held_companies_summary: the MSFT-less list (two rows), generated two days after the data day.
export const heldStale = () =>
  withValues(heldOk, {
    'card/notes/0': heldNote,
    'card/rows': heldOk.card.rows.slice(0, 2),
    'card/rows/0/earnings/text': '10-28',
    'card/say': 'Holding 9 · 2 with earnings within 21 days · News, last 5 days: no data source yet.',
    'card/stale/is_stale': true,
    'card/stale/text': 'Data stale: data day 10-23',
    generated_at: '2026-10-25T21:00:00+08:00',
  })

// No rows, no data_times, one gap that cannot name its reason; the run is partial.
export const heldGap = () =>
  withValues(heldOk, {
    'card/data_times_text': 'Data day 10-23',
    'card/gaps/0/reason': 'missing_input',
    'card/gaps/0/text': 'Held companies: not enough data, reason unknown',
    'card/notes/0': heldNote,
    'card/rows': [],
    'card/say': 'Held companies: not enough data, reason unknown',
    data_times: [],
    run_status: 'partial',
  })

export const heldBadVersion = () => withVersion(heldOk, 99)

export const householdStale = () =>
  withValues(householdOk, {
    'card/stale/text': 'Data stale · data day 10-21',
    'card/tiles/net_worth/caption/text': householdUsd,
    generated_at: '2026-10-24T12:30:00+08:00',
  })

// Month to date and the cash share are missing: two gap figures, two gap entries, one note less.
export const householdGap = () => {
  const noStatement = { reason: 'missing_input', text: 'No daily statement this month yet' }
  const noCountry = { reason: 'missing_input', text: 'No country breakdown, cash share not shown yet' }
  return withValues(householdOk, {
    'card/data_times_text': 'Net value 10-21 · Cash 10-21 · Previous trading day 10-21',
    'card/gaps': [noStatement, noCountry],
    'card/notes': [householdOk.card.notes[0]!],
    'card/tiles/cash/figure': noCountry,
    'card/tiles/month_to_date/caption': noStatement,
    'card/tiles/month_to_date/figure': noStatement,
    'card/tiles/net_worth/caption/text': householdUsd,
    run_status: 'partial',
  })
}

export const householdBadVersion = () => withVersion(householdOk, 7)

// The retail-sales event is gone and the two events left have no previous reading.
const macroEvents = () => [
  withValue(macroOk.card.events[0]!, 'previous', noPrevious),
  withValue(macroOk.card.events[1]!, 'previous', noPrevious),
]

export const macroStale = () =>
  withValues(macroOk, {
    'card/events': macroEvents(),
    'card/stale/text': 'Data stale: data day 10-23',
    generated_at: '2026-10-28T09:30:00+08:00',
  })

// The ease reading is missing altogether (a gap in place of the gauge) and no data_times are left.
export const macroGap = () => {
  const noEase = { reason: 'no_data', text: 'Ease: no data yet, no stored reading' }
  return withValues(macroOk, {
    'card/data_times_text': 'Ease data day n/a; event dates follow the release calendar, no release time.',
    'card/ease': noEase,
    'card/events': macroEvents(),
    'card/gaps': [noEase, macroOk.card.gaps[0]!],
    'card/say': 'Ease: no data yet. The event this week is CPI.',
    'card/stale/data_time': '2026-10-26T09:30:00+08:00',
    'card/stale/text': 'No data day',
    data_times: [],
  })
}

export const macroBadVersion = () => withVersion(macroOk, 3)

// home_page: an unknown top-level version, and a member (macro) of an unknown version under a valid page version.
export const homeBadVersion = () => withVersion(homeOk, 2)
export const homeBadMember = () => withValue(homeOk, 'macro/schema_version', 3)
