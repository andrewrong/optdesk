// Synthetic overview (the Overview of page.option_candidates_page v2, R-optdesk-376) on top of the by_company view:
// AAA has rows in and out of range, CCC has only an out-of-range row. The orders are deliberately not the order of
// the rows, of the strikes or of the yields, so only the payload order gives the expected result.
import type { Overview, OverviewRow, TierView, Verdict } from '../../../../src/generated/option_candidates_page.v2'
import { bycompany } from './bycompany'

const sellable: Verdict = { id: 'sellable', word: 'ov 有可卖', glyph: '✓', tone: 'success' }
const outBand: Verdict = { id: 'out_band', word: 'ov 暂无可卖', glyph: '!', tone: 'warn' }

const tiers = {
  fits: { id: 'fits', word: 'ov 适合', glyph: '✓' },
  check: { id: 'check', word: 'ov 待查', glyph: '!' },
  wide: { id: 'wide_spread_limit', word: 'ov 价差宽', glyph: '!' },
}

type Over = { tier?: keyof typeof tiers; out?: string; below?: boolean; earnings?: boolean }

const row = (id: string, strike: string, o: Over = {}): OverviewRow => ({
  id,
  tier: tiers[o.tier ?? 'fits'],
  in_range: o.out === undefined,
  out_reason: o.out ?? null,
  contract: { strike, expiry: '01-15', dte: 'ov 23 天' },
  margin: { main: `ov margin ${id}`, sub: `ov margin sub ${id}` },
  below_spot: { main: `ov below ${id}`, sub: null },
  premium: { main: `ov premium ${id}`, sub: null },
  yield: `ov yield ${id}`,
  flags: { below_buy: o.below ?? false, earnings_before_expiry: o.earnings ?? false },
})

const label = (id: string, text = `ov ${id}`) => ({ id, label: text })
const counts = ['fits', 'check', 'wide', 'grey']

export const overview: Overview = {
  companies: [
    {
      key: 'AAA',
      ticker: 'AAA',
      verdict: sellable,
      spot: 'ov $96.50',
      buy_price: 'ov $90.00',
      buy_source: { code: 'hand', label: 'ov 手填', gloss: 'ov 手填说明', tone: 'info' },
      spot_vs_buy: { text: 'ov 高 7%', tone: 'warn' },
      next_earnings: 'ov 01-28',
      best_yield: 'ov 87.5%',
      counts: { fits: 'f3', check: 'c1', wide: 'w2', grey: 'g4' },
      anchor: 'AAA',
    },
    {
      key: 'CCC',
      ticker: 'CCC',
      verdict: outBand,
      spot: 'ov $50.00',
      buy_price: null,
      buy_source: null,
      spot_vs_buy: null,
      next_earnings: 'ov 未知',
      best_yield: null,
      counts: { fits: 'f0', check: 'c1', wide: 'w0', grey: 'g0' },
      anchor: 'CCC',
    },
  ],
  groups: [
    {
      key: 'AAA',
      rows: [
        row('r1', 'ov $85', { below: true }),
        row('r2', 'ov $88', { tier: 'check', earnings: true }),
        row('r3', 'ov $80', { tier: 'wide', below: true, earnings: true }),
        row('x1', 'ov $70', { out: 'ov Delta 不在范围' }),
      ],
      orders: {
        yield: ['r2', 'r1', 'r3', 'x1'],
        margin: ['r3', 'r2', 'r1', 'x1'],
        below_spot: ['r1', 'r3', 'r2', 'x1'],
      },
    },
    {
      key: 'CCC',
      rows: [row('y1', 'ov $44', { tier: 'check', out: 'ov 价外不足' })],
      orders: { yield: ['y1'], margin: ['y1'], below_spot: ['y1'] },
    },
  ],
  texts: {
    companies_title: 'ov 公司一览',
    companies_note: 'ov 一览说明',
    contracts_title: 'ov 全部合约',
    contracts_note: 'ov 合约说明',
    company_columns: ['company', 'verdict', 'spot', 'buy_price', 'spot_vs_buy', 'next_earnings', 'best_yield', ...counts].map((id) => label(id)),
    columns: ['tier', 'strike', 'expiry', 'margin', 'below_spot', 'premium', 'yield', 'out_reason'].map((id) => label(id)),
    group_labels: ['spot', 'buy_price', 'spot_vs_buy', 'next_earnings', 'best_yield', ...counts].map((id) => label(id, `gl ${id}`)),
    scope_labels: { in_range: 'ov 范围内 3', all: 'ov 全部 5' },
    tier_label: 'ov 档位',
    tier_filters: [label('all', 'ov 不限'), label('fits', 'ov 适合'), label('check', 'ov 待查'), label('wide_spread_limit', 'ov 价差宽')],
    flag_filters: [label('below_buy', 'ov 只看低于'), label('earnings_before_expiry', 'ov 排除财报')],
    sort_label: 'ov 组内排序',
    sorts: [label('yield', 'ov 按年化'), label('margin', 'ov 按边际'), label('below_spot', 'ov 按距现价')],
    earnings_badge: 'ov 到期前财报',
    outside_badge: 'ov 范围外',
    range_title: 'ov 筛选范围：',
    range: [{ label: 'ov 到期', value: 'ov 23–38 天' }],
  },
}

export const withOverview: TierView = { ...structuredClone(bycompany), overview }
