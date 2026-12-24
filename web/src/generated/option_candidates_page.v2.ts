// Code generated from contracts/, DO NOT EDIT.
/* eslint-disable */

export type Id = string;
/**
 * An RFC 3339 time with any offset.
 */
export type Timestamp = string;
/**
 * An RFC 3339 time with any offset.
 */
export type Timestamp1 = string;
export type Id1 = string;
export type RunStatus = "ok" | "partial" | "failed";
/**
 * An RFC 3339 time with any offset.
 */
export type Timestamp2 = string;
export type IsStale = boolean;
export type Text = string;
export type Text1 = string;
/**
 * One kind of candidate. gap is non-null exactly when main and other are both null.
 */
export type Group = (
  | {
      main?: null;
      other?: null;
      gap?: Gap;
      [k: string]: unknown;
    }
  | ((
      | {
          main?: Table;
          [k: string]: unknown;
        }
      | {
          other?: Table;
          [k: string]: unknown;
        }
    ) & {
      gap?: null;
      [k: string]: unknown;
    })
) & {
  kind: "short_put" | "covered_call" | "held_call_guard";
  title: Text1;
  /**
   * Date text of the rows of this group, or null.
   */
  day: Text1 | null;
  /**
   * True when day is before the build day.
   */
  stale: boolean;
  counts: Counts;
  main: null | Table;
  other: null | Table;
  gap: Gap | null;
  /**
   * Currency of the rows of this group as three upper-case letters (JPY for the Japanese group); null or absent for the US groups. Additive and optional.
   */
  currency?: string | null;
  /**
   * One-line note of the group, or null. Additive and optional.
   */
  note?: Text1 | null;
  /**
   * Size and blocking reasons of all the not-passed rows of the group, of which the other table shows at most 30. Additive and optional.
   */
  other_summary?: {
    total: number;
    reasons: {
      code: string;
      text: string;
      count: number;
    }[];
    note: string;
  };
  /**
   * Counts of the rows by limit, or null. Additive and optional.
   */
  limit_counts?:
    | {
        limit: Text1;
        count: number;
        text: Text1;
      }[]
    | null;
  /**
   * For each Japanese name with no candidate row, its outcome (an open string), its Chinese text and its counts; additive and optional.
   */
  name_outcomes?: {
    name: Text1;
    outcome: string;
    text: Text1;
    counts: Text1;
  }[];
} & {
  kind: "short_put" | "covered_call" | "held_call_guard";
  title: Text1;
  /**
   * Date text of the rows of this group, or null.
   */
  day: Text1 | null;
  /**
   * True when day is before the build day.
   */
  stale: boolean;
  counts: Counts;
  main: null | Table;
  other: null | Table;
  gap: Gap | null;
  /**
   * Currency of the rows of this group as three upper-case letters (JPY for the Japanese group); null or absent for the US groups. Additive and optional.
   */
  currency?: string | null;
  /**
   * One-line note of the group, or null. Additive and optional.
   */
  note?: Text1 | null;
  /**
   * Size and blocking reasons of all the not-passed rows of the group, of which the other table shows at most 30. Additive and optional.
   */
  other_summary?: {
    total: number;
    reasons: {
      code: string;
      text: string;
      count: number;
    }[];
    note: string;
  };
  /**
   * Counts of the rows by limit, or null. Additive and optional.
   */
  limit_counts?:
    | {
        limit: Text1;
        count: number;
        text: Text1;
      }[]
    | null;
  /**
   * For each Japanese name with no candidate row, its outcome (an open string), its Chinese text and its counts; additive and optional.
   */
  name_outcomes?: {
    name: Text1;
    outcome: string;
    text: Text1;
    counts: Text1;
  }[];
} & {
  kind: "short_put" | "covered_call" | "held_call_guard";
  title: Text1;
  /**
   * Date text of the rows of this group, or null.
   */
  day: Text1 | null;
  /**
   * True when day is before the build day.
   */
  stale: boolean;
  counts: Counts;
  main: null | Table;
  other: null | Table;
  gap: Gap | null;
  /**
   * Currency of the rows of this group as three upper-case letters (JPY for the Japanese group); null or absent for the US groups. Additive and optional.
   */
  currency?: string | null;
  /**
   * One-line note of the group, or null. Additive and optional.
   */
  note?: Text1 | null;
  /**
   * Size and blocking reasons of all the not-passed rows of the group, of which the other table shows at most 30. Additive and optional.
   */
  other_summary?: {
    total: number;
    reasons: {
      code: string;
      text: string;
      count: number;
    }[];
    note: string;
  };
  /**
   * Counts of the rows by limit, or null. Additive and optional.
   */
  limit_counts?:
    | {
        limit: Text1;
        count: number;
        text: Text1;
      }[]
    | null;
  /**
   * For each Japanese name with no candidate row, its outcome (an open string), its Chinese text and its counts; additive and optional.
   */
  name_outcomes?: {
    name: Text1;
    outcome: string;
    text: Text1;
    counts: Text1;
  }[];
} & {
  kind: "short_put" | "covered_call" | "held_call_guard";
  title: Text1;
  /**
   * Date text of the rows of this group, or null.
   */
  day: Text1 | null;
  /**
   * True when day is before the build day.
   */
  stale: boolean;
  counts: Counts;
  main: null | Table;
  other: null | Table;
  gap: Gap | null;
  /**
   * Currency of the rows of this group as three upper-case letters (JPY for the Japanese group); null or absent for the US groups. Additive and optional.
   */
  currency?: string | null;
  /**
   * One-line note of the group, or null. Additive and optional.
   */
  note?: Text1 | null;
  /**
   * Size and blocking reasons of all the not-passed rows of the group, of which the other table shows at most 30. Additive and optional.
   */
  other_summary?: {
    total: number;
    reasons: {
      code: string;
      text: string;
      count: number;
    }[];
    note: string;
  };
  /**
   * Counts of the rows by limit, or null. Additive and optional.
   */
  limit_counts?:
    | {
        limit: Text1;
        count: number;
        text: Text1;
      }[]
    | null;
  /**
   * For each Japanese name with no candidate row, its outcome (an open string), its Chinese text and its counts; additive and optional.
   */
  name_outcomes?: {
    name: Text1;
    outcome: string;
    text: Text1;
    counts: Text1;
  }[];
};
export type Cell = ValueCell | Gap;
/**
 * An expansion field of a TierRow: [def, value] or [def, value, gap, badges]; def is an index into TierView.field_defs and badges are indexes into TierView.badge_defs.
 */
export type RowField = [number, string | null] | [number, string | null, Gap | null, number[]];

/**
 * The option candidates page: the stored short puts, covered calls and guard rows of the last run. A render of rows a producer writes; nothing is computed here. Version 2 of page.option_candidates_page (R-optdesk-23): in short_put_tiers and short_put_tiers_jpy the badges and fields of the rows are sent once in TierView.badge_defs and field_defs and each use is an index; a field is an array; null badges, notes, line and pair subs and gaps are left out; TierRow has no company. Everything else is as version 1.
 */
export interface OptionCandidatesPage {
  schema: "option_candidates_page";
  schema_version: 2;
  run_id: Id;
  build_id: Id;
  scope: Id;
  generated_at: Timestamp;
  data_times: SourceTime[];
  run_status: RunStatus;
  stale: StaleLabel | null;
  title: Text1;
  notes: Text1[];
  gaps: Gap[];
  /**
   * Date text of the option chain day, or null.
   */
  chain_day: Text1 | null;
  /**
   * Time the run was computed, text in the owner zone, or null.
   */
  computed_at: Text1 | null;
  rule_version: Text1 | null;
  estimate_note: string;
  /**
   * One to four groups in the order short_put, the yen short_put when present, covered_call, held_call_guard.
   *
   * @minItems 1
   * @maxItems 4
   */
  groups: [Group] | [Group, Group] | [Group, Group, Group] | [Group, Group, Group, Group];
  stale_after?: Timestamp;
  /**
   * The grouped short put list, or null. Additive and optional; every figure is text.
   */
  short_put_list?: ShortList | null;
  /**
   * The tier view of the stored short puts, or null. Additive and optional; every figure is text.
   */
  short_put_tiers?: TierView | null;
  /**
   * The yen tier view of the stored yen short puts, or null. Built from the JP group; additive and optional; every figure is text.
   */
  short_put_tiers_jpy?: TierView | null;
  /**
   * The yen grouped short put list, or null. Built from the JP group; additive and optional; every figure is text.
   */
  short_put_list_jpy?: ShortList | null;
  subtitle?: Text1;
  /**
   * How many names came from the open chain, from the last close, and with no candidate; additive and optional. none is left out when the stored candidates cannot give it.
   */
  source_counts?: {
    open: number;
    eod_fallback: number;
    none?: number;
  };
  /**
   * The words of the page head, in Chinese; additive and optional.
   */
  head_labels?: {
    data_day: Text1;
    run_status: Text1;
    run_status_text: Text1;
    rule_version: Text1;
  } | null;
  /**
   * The state of the manual re-capture requests of today (R-optdesk-185): one entry per market (symbol empty) and per underlying asked. Additive and optional.
   */
  recaptures?: RecaptureState[];
  /**
   * The open scan progress of each market with an open plan today (R-optdesk-202); a market with no plan has no entry. Additive and optional.
   */
  scan_progress?: ScanProgress[];
  /**
   * The tab the page opens: short_put:JPY on a Tokyo weekday before 15:30 in the page zone when the yen group exists, else short_put. The front end reads it and computes no time (R-optdesk-242).
   */
  default_tab?: string;
  company_view?: CompanyView;
}
/**
 * The data time of one source behind the card.
 */
export interface SourceTime {
  data_time: Timestamp1;
  source: Id1;
}
/**
 * The times and the label. The producer sets is_stale; the browser compares no clock.
 */
export interface StaleLabel {
  data_time: Timestamp2;
  is_stale: IsStale;
  text: Text;
}
/**
 * A named data gap, used in place of a value that cannot be shown. Never a zero. The reasons of common.v2 plus no_rows (a group without rows in its lookback), no_run (no stored run) and unreadable (a stored value that cannot be shown).
 */
export interface Gap {
  kind: "gap";
  reason:
    | "missing_quote"
    | "no_data"
    | "unsupported_currency"
    | "not_built"
    | "no_reader"
    | "no_news_source"
    | "no_rule"
    | "market_closed"
    | "stale"
    | "flex_time_unknown"
    | "jp_slice_missing"
    | "missing_input"
    | "stale_input"
    | "no_rows"
    | "no_run"
    | "unreadable";
  text: Text1;
}
export interface Table {
  columns: Column[];
  rows: Row[];
}
export interface Column {
  id: Id;
  label: Text1;
  align: "left" | "right";
  hint: Text1 | null;
}
export interface Row {
  id: string;
  /**
   * Column id to Cell.
   */
  cells: {
    [k: string]: Cell;
  };
  /**
   * Only on other rows; empty on main rows.
   */
  reasons: Reason[];
}
export interface ValueCell {
  text: string;
  value: number | null;
  badges: Text1[];
  tone: "up" | "down" | "flat" | "none";
}
/**
 * Why a row is blocked or unknown. gate and code are patterns, not enums, so a new gate needs no schema change.
 */
export interface Reason {
  gate: string;
  status: "block" | "unknown";
  code: string;
  text: Text1;
}
/**
 * The stored row counts of the group.
 */
export interface Counts {
  ok: number;
  blocked: number;
  unknown: number;
}
/**
 * The grouped short put list, or null. Additive and optional; every figure is text.
 */
export interface ShortList {
  run_day: Text1;
  counts: Text1;
  caveat: Text1 | null;
  filters: Filter[];
  dropped: Text1 | null;
  dropped_items: DroppedItem[];
  columns: TierColumn[];
  groups: ShortGroup[];
  folded_title: Text1;
}
export interface Filter {
  id: Text1;
  label: Text1;
  value: Text1;
  hint: Text1;
}
export interface DroppedItem {
  code: Text1;
  label: Text1;
  count: Text1;
  hint: Text1;
}
export interface TierColumn {
  id: Text1;
  label: Text1;
  hint: Text1 | null;
}
export interface ShortGroup {
  ticker: Text1;
  spot: Text1;
  summary: Text1;
  rows: ShortRow[];
}
export interface ShortRow {
  key: Text1;
  strike: Pair;
  expiry: Pair;
  otm: Pair;
  delta: Pair;
  premium: Pair;
  annualized: Pair;
  buy: Pair;
  buy_source: Badge | null;
  buy_link: Text1 | null;
  badges: Badge[];
}
/**
 * A Pair with a gap has the gap text in main and sub null.
 */
export interface Pair {
  main: Text1;
  sub: Text1 | null;
  gap: Gap | null;
}
export interface Badge {
  code: Text1;
  label: Text1;
  gloss: Text1;
  tone: "warn" | "info" | "none";
}
/**
 * The short puts sorted into tiers, from docs/design/candidates-tiers.md#Interface.
 */
export interface TierView {
  chain_day: Text1;
  companies: Company[];
  common: Mark[];
  kept: Text1 | null;
  kept_note?: Text1 | null;
  stored_title?: Text1 | null;
  idle_note?: Text1 | null;
  buy_hint?: Text1 | null;
  spot_hint?: Text1 | null;
  legend: LegendItem[];
  columns: TierColumn[];
  tiers: Tier[];
  strip_labels?: {
    spot: Text1;
    buy_price: Text1;
    next_earnings: Text1;
    contracts: Text1;
    fits: Text1;
    check: Text1;
    grey: Text1;
    grey_hint: Text1;
  };
  card_note?: Text1 | null;
  heads?: {
    companies: Text1;
    companies_note: Text1;
    tiers: Text1;
  };
  by_company?: ByCompany;
  /**
   * The dictionary of the badges of the rows: a badge of a TierRow or RowField is an index into it.
   */
  badge_defs: Badge[];
  /**
   * The dictionary of the fields of the rows: a RowField's first item is an index into it.
   */
  field_defs: FieldDef[];
  put_hidden?: PutHidden;
  overview?: Overview;
}
export interface Company {
  key: Text1;
  ticker: Text1;
  spot: Text1;
  spot_day: Text1;
  buy_price: Text1 | null;
  buy_price_note: Text1 | null;
  next_earnings: Text1;
  counts: Text1;
  valuation?: ValueLine | null;
  buy_source?: Badge | null;
  tier?: {
    id: "fits" | "check" | "grey";
    word: Text1;
    glyph: Text1;
  };
  count_parts?: {
    fits: Text1;
    check: Text1;
    grey: Text1;
  };
  spot_text?: Text1 | null;
  spot_note?: Text1 | null;
  price_note?: Text1 | null;
  earnings_text?: Text1;
  source_badge?: Badge | null;
  spot_at?: Text1 | null;
  quote_at?: Text1 | null;
  spot_stale?: boolean;
  put_distance?: PutDistance;
  /**
   * Address of the page with every row of this company, generated by the backend (R-optdesk-248).
   */
  all_url?: string;
}
/**
 * The valuation line and the gate buy price of a strip, from docs/design/candidates-valuation-line.md#Interface.
 */
export interface ValueLine {
  label: Text1;
  text: Text1;
  hint: Text1 | null;
  reason:
    | ("no_profile" | "ambiguous" | "removed" | "no_review" | "no_tables" | "currency" | "bad_input" | "read_failed")
    | null;
  gate_label: Text1;
  gate_text: Text1;
  gate_hint: Text1 | null;
  line_label?: Text1;
  line_text?: Text1;
  run_state?: "used" | "not_used" | "none";
  note?: Text1 | null;
}
/**
 * The put distance threshold that applies to a company (R-optdesk-242): puts with a strike above spot x (1 - threshold) are not shown; text is the sentence for the company head.
 */
export interface PutDistance {
  threshold_pct: string;
  reason?: "reasonable_price" | "jp";
  hidden: number;
  text: string;
}
/**
 * An info mark said once above the table.
 */
export interface Mark {
  code: Text1;
  label: Text1;
  gloss: Text1;
}
/**
 * One line of the legend; text is Chinese with the current values.
 */
export interface LegendItem {
  tier: Text1;
  title: Text1;
  text: Text1;
}
export interface Tier {
  id:
    | "fits"
    | "check"
    | "wide_spread_limit"
    | "grey_no_buy_price"
    | "grey_no_spot"
    | "grey_in_the_money"
    | "grey_no_bid"
    | "grey_above_buy_price"
    | "grey_bad_input";
  word: Text1;
  icon: "check" | "alert" | "minus";
  title: Text1;
  explain: Text1;
  collapsed: boolean;
  rows: TierRow[];
  /**
   * Optional: one entry per company of the tier, in the order of its first row, with its row count and row ids.
   */
  companies?: {
    company: Text1;
    count: number;
    row_ids: string[];
  }[];
}
/**
 * A row holds only what the web reads of it in the layout of its TierView. With by_company: a row named by a block's row_ids has contract, margin, below_spot, premium, badges, notes, tier and fields; a row of a block's folded.row_ids has line; a row named by no block is its id only. Without by_company: every row has contract, margin, below_spot, premium, badges and notes, plus line when it sits in a collapsed tier without a tier of its own and fields otherwise. An absent badges, notes or fields is an empty list.
 */
export interface TierRow {
  id: Text1;
  contract?: Contract;
  margin?: TierPair;
  below_spot?: TierPair;
  premium?: TierPair;
  /**
   * Indexes into TierView.badge_defs; absent means none.
   */
  badges?: number[];
  /**
   * Indexes into TierView.badge_defs; absent means none.
   */
  notes?: number[];
  fields?: RowField[];
  line?: Text1;
  tier?: {
    id: "fits" | "check" | "wide_spread_limit";
    word: Text1;
    glyph: Text1;
  };
}
export interface Contract {
  name: Text1;
  strike: Text1;
  expiry: Text1;
  dte: Text1;
}
/**
 * A Pair whose sub and gap are left out when null.
 */
export interface TierPair {
  main: Text1;
  sub?: Text1 | null;
  gap?: Gap;
}
/**
 * The company-block layout of the tier view; absent means the flat tier bands. Blocks are in the order to draw.
 */
export interface ByCompany {
  heading_note: Text1;
  legend: LegendItem[];
  columns: TierColumn[];
  blocks: CompanyBlock[];
}
/**
 * One company; row_ids are TierRow.id values of rows that stay in tiers[].rows.
 */
export interface CompanyBlock {
  company: Text1;
  verdict: Verdict;
  verdict_text: Text1;
  best_yield: Text1 | null;
  /**
   * Address of the company's one-stock option page; left out when the company has no usable key.
   */
  stock_url?: string;
  row_ids: Text1[];
  folded: Folded | null;
}
export interface Verdict {
  id: "sellable" | "out_band" | "above_buy" | "no_buy_price" | "no_quote" | "blocked";
  word: Text1;
  glyph: Text1;
  tone: "success" | "warn" | "muted";
}
export interface Folded {
  title: Text1;
  summary: Text1;
  reasons: {
    code: Text1;
    label: Text1;
    count: Text1;
  }[];
  row_ids: Text1[];
}
export interface FieldDef {
  id: Text1;
  label: Text1;
  hint: Text1 | null;
}
/**
 * How many puts of a group the distance rule hid, with the thresholds, as text.
 */
export interface PutHidden {
  count: number;
  text: string;
}
/**
 * Every contract of the tier view, one company line and one group per company in the order of the judge (R-optdesk-376). The page shows the orders as sent.
 */
export interface Overview {
  companies: OverviewCompany[];
  groups: OverviewGroup[];
  texts: OverviewTexts;
  /**
   * The tier filter the page starts with.
   */
  default_tier?: "fits" | "all";
}
export interface OverviewCompany {
  key: Text1;
  ticker: Text1;
  verdict: Verdict;
  spot: Text1;
  buy_price: Text1 | null;
  buy_source: Badge | null;
  spot_vs_buy: OverviewSpotVsBuy | null;
  next_earnings: Text1;
  best_yield: Text1 | null;
  counts: OverviewCounts;
  anchor: Text1;
  /**
   * The sentence of a verdict that is not sellable, the one of the company block; null when sellable.
   */
  reason?: Text1 | null;
  spot_note?: Text1 | null;
  spot_stale?: boolean;
  quote_at?: Text1 | null;
  /**
   * Where the option quotes came from and when, for the company table.
   */
  quote_short?: string;
  /**
   * The same, for the head of the company's group.
   */
  quote_text?: string;
  /**
   * The quotes are the close of the previous trading day.
   */
  quote_eod?: boolean;
  /**
   * How many puts too close to the price are hidden; null when none.
   */
  hidden_text?: Text1 | null;
  all_url?: string;
  stock_url?: string | null;
}
export interface OverviewSpotVsBuy {
  text: Text1;
  tone: "warn" | "success";
}
export interface OverviewCounts {
  fits: Text1;
  check: Text1;
  wide: Text1;
  grey: Text1;
}
export interface OverviewGroup {
  key: Text1;
  rows: OverviewRow[];
  orders: OverviewOrders;
}
export interface OverviewRow {
  id: Text1;
  tier: OverviewTier;
  in_range: boolean;
  out_reason: Text1 | null;
  contract: OverviewContract;
  margin: OverviewPair;
  below_spot: OverviewPair;
  premium: OverviewPair;
  yield: Text1 | null;
  flags: OverviewFlags;
}
export interface OverviewTier {
  id: Text1;
  word: Text1;
  glyph: Text1;
}
export interface OverviewContract {
  strike: Text1;
  expiry: Text1;
  dte: Text1;
}
export interface OverviewPair {
  main: Text1;
  sub: Text1 | null;
}
export interface OverviewFlags {
  below_buy: boolean;
  earnings_before_expiry: boolean;
}
export interface OverviewOrders {
  yield: Text1[];
  margin: Text1[];
  below_spot: Text1[];
}
export interface OverviewTexts {
  companies_title: Text1;
  companies_note: Text1;
  contracts_title: Text1;
  contracts_note: Text1;
  company_columns: OverviewLabel[];
  columns: OverviewLabel[];
  group_labels: OverviewLabel[];
  scope_labels: OverviewScopes;
  tier_label: Text1;
  tier_filters: OverviewLabel[];
  flag_filters: OverviewLabel[];
  sort_label: Text1;
  sorts: OverviewLabel[];
  earnings_badge: Text1;
  outside_badge: Text1;
  /**
   * When the candidates were computed and how many companies use each quote source.
   */
  quote_summary?: string;
  range_title: Text1;
  range: OverviewBound[];
}
export interface OverviewLabel {
  id: Text1;
  label: Text1;
}
export interface OverviewScopes {
  in_range: Text1;
  all: Text1;
}
export interface OverviewBound {
  label: Text1;
  value: Text1;
}
export interface RecaptureState {
  market: "us" | "jp";
  /**
   * The underlying symbol; empty for the whole market.
   */
  symbol: string;
  state: "queued" | "running" | "done" | "refused" | "failed" | "interrupted";
  keys_done: number;
  keys_total: number;
  /**
   * Chinese reason of a refused, failed or interrupted request.
   */
  reason_text?: string;
}
export interface ScanProgress {
  market: "us" | "jp";
  /**
   * Contracts of the open plan of the day.
   */
  planned: number;
  /**
   * Planned contracts with a stored open row of the day.
   */
  captured: number;
  percent: number;
  /**
   * scanning while a capture batch of the market runs, else ended.
   */
  state: "scanning" | "ended";
  /**
   * Planned minus captured when ended; 0 while scanning.
   */
  missing: number;
  /**
   * The first stored open row of the day, page zone.
   */
  first_at?: string;
  /**
   * The last stored open row of the day, page zone.
   */
  last_at?: string;
  /**
   * The span of the scan in the page zone and the exchange zone.
   */
  time_text?: string;
  /**
   * Set once the scan has ended: ok when at least 80% of the planned contracts have a usable open quote, else check. Absent while scanning.
   */
  health?: "ok" | "check";
}
/**
 * Present on the one-company page (GET /options/candidates?company=<key>): whose rows it lists and the address of the whole page (R-optdesk-248).
 */
export interface CompanyView {
  key: string;
  ticker: string;
  total: number;
  text: string;
  back_url: string;
}
