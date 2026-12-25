// Code generated from contracts/, DO NOT EDIT.
/* eslint-disable */

export type Id = string;
/**
 * An RFC 3339 time with any offset.
 */
export type Timestamp = string;
export type Text = string;
export type Optional = string;

/**
 * View model of one company: what answers whether it is worth buying, block by block in the order of the design. A block without data says why. Every figure and text is written by the builder; the view computes nothing.
 */
export interface CompanyPage {
  schema: "company_page";
  schema_version: 1;
  run_id: Id;
  built_at: Timestamp;
  company: Company | null;
  choices: Choice[];
  header: Header | null;
  summary: Summary | null;
  health: Health | null;
  price: Price | null;
  cash: Cash | null;
  quarters: Quarters | null;
  position: Position | null;
  puts: Puts | null;
  sources: Sources | null;
  gaps: Gap[];
}
export interface Company {
  key: Text;
  symbol: Text;
  name: Optional;
  currency: Optional;
}
export interface Choice {
  key: Text;
  label: Text;
  path: Text;
}
export interface Header {
  title: Text;
  price_text: Text;
}
export interface Summary {
  tags: Tag[];
  sentence: Text;
  cards: Card[];
}
export interface Tag {
  text: Text;
  tone: "good" | "info" | "warn" | "bad";
}
export interface Card {
  key: "distance" | "position" | "pe";
  label: Text;
  value: Optional;
  note: Optional;
}
export interface Health {
  title: Text;
  sentence: Optional;
  reason: Optional;
  aspects: Aspect[];
  footnote: Optional;
}
export interface Aspect {
  key: Text;
  name: Text;
  segments: ("pass" | "fail")[];
  count_text: Text;
  summary: Text;
  items: Item[];
}
export interface Item {
  key: Text;
  state: "pass" | "fail" | "no_data" | "not_applicable";
  label: Text;
  text: Text;
}
export interface Price {
  title: Text;
  sentence: Optional;
  reason: Optional;
  chart: Chart | null;
  footnote: Optional;
  link: Link | null;
}
export interface Chart {
  aria: Text;
  zones: Zone[];
  heavy: Mark;
  close: Mark;
}
export interface Zone {
  key: "buy" | "fair" | "trim";
  label: Text;
  range: Text;
  left: Text;
  right: Text;
}
export interface Mark {
  label: Text;
  left: Text;
}
export interface Link {
  label: Text;
  path: Text;
}
export interface Cash {
  title: Text;
  sentence: Optional;
  reason: Optional;
  rows: CashRow[];
  footnote: Optional;
  note: Optional;
}
export interface CashRow {
  key: "conservative" | "neutral" | "optimistic" | "fair" | "close";
  name: Text;
  note: Text;
  value: Text;
  width: Text;
}
export interface Quarters {
  title: Text;
  sentence: Optional;
  reason: Optional;
  bars: Bar[];
  footnote: Optional;
  link: Link | null;
}
export interface Bar {
  label: Text;
  revenue_text: Text;
  revenue_height: Text;
  income_text: Text;
  income_height: Text;
  latest: boolean;
}
export interface Position {
  title: Text;
  sentence: Optional;
  reason: Optional;
  bars: ExposureBar[];
  footnote: Optional;
  notes: Text[];
}
export interface ExposureBar {
  key: "now" | "assigned";
  label: Text;
  text: Text;
  stock: Text;
  added: Optional;
}
export interface Puts {
  title: Text;
  sentence: Optional;
  reason: Optional;
  columns: Text[];
  rows: PutRow[];
  footnote: Optional;
  link: Link | null;
}
export interface PutRow {
  contract: Text;
  mark: Optional;
  premium: Text;
  yield: Optional;
  below: Optional;
  zone: Text;
  tone: "good" | "none";
}
export interface Sources {
  title: Text;
  lines: Text[];
  link: Link | null;
}
export interface Gap {
  kind: "gap";
  reason: Text;
  text: Text;
}
