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
 * View model of the today page: the summary, the macro picture, the companies, the account and the days ahead, in that order. A block without data says why in its reason. Every figure and text is written by the builder; the view computes nothing. Widths are percentages without the sign.
 */
export interface TodayPage {
  schema: "today_page";
  schema_version: 1;
  run_id: Id;
  built_at: Timestamp;
  title: Text;
  date_text: Text;
  summary: Summary;
  macro: Macro;
  company: Company;
  account: Account;
  coming: Coming;
  data: Data;
}
export interface Summary {
  sentence: Text;
  cards: Card[];
}
export interface Card {
  key: "macro" | "company" | "account";
  label: Text;
  value: Text;
  note: Optional;
  tone: "warn" | "none";
}
export interface Macro {
  environment: Environment;
  sectors: Sectors;
  trend: Trend;
}
export interface Environment {
  title: Text;
  sentence: Optional;
  reason: Optional;
  rows: EnvironmentRow[];
  link: Link;
}
export interface EnvironmentRow {
  key: "treasury" | "high_yield" | "vix" | "sp500" | "overnight";
  label: Text;
  value: Text;
  change: Optional;
  effect: "help" | "hurt" | "flat";
  text: Optional;
}
export interface Link {
  label: Text;
  path: Text;
}
export interface Sectors {
  title: Text;
  sentence: Optional;
  reason: Optional;
  rows: SectorRow[];
  footnote: Optional;
}
export interface SectorRow {
  name: Text;
  text: Text;
  up: boolean;
  width: Text;
}
export interface Trend {
  title: Text;
  sentence: Optional;
  reason: Optional;
  heads: Text[];
  rows: TrendRow[];
  legend: Legend[];
  footnote: Optional;
  link: Link;
}
export interface TrendRow {
  name: Text;
  cells: Cell[];
  state: Text;
  tone: "up" | "down" | "none";
  near: Text;
}
export interface Cell {
  title: Text;
  band: string;
}
export interface Legend {
  band: "strong_3_up" | "strong_1_3" | "flat" | "weak_1_3" | "weak_3_up";
  text: Text;
}
export interface Company {
  changes: Changes;
  nearest: Nearest;
}
export interface Changes {
  title: Text;
  sentence: Optional;
  reason: Optional;
  rows: ChangeRow[];
  footnote: Optional;
}
export interface ChangeRow {
  key: Text;
  name: Text;
  move: Text;
  tone: "up" | "down" | "none";
  what: Optional;
  note: Optional;
  path: Text;
}
export interface Nearest {
  title: Text;
  sentence: Optional;
  reason: Optional;
  rows: NearRow[];
  footnote: Optional;
  link: Link;
}
export interface NearRow {
  key: Text;
  name: Text;
  price: Text;
  distance: Text;
  width: Text;
}
export interface Account {
  title: Text;
  sentence: Optional;
  reason: Optional;
  items: Item[];
  link: Link;
}
export interface Item {
  tag: Text;
  tone: "act" | "warn";
  title: Text;
  detail: Optional;
  /**
   * What to do about the item; absent or empty when the builder has nothing to say.
   */
  action?: string;
}
export interface Coming {
  title: Text;
  sentence: Optional;
  reason: Optional;
  rows: ComingRow[];
}
export interface ComingRow {
  date: Text;
  text: Text;
  note: Optional;
}
export interface Data {
  title: Text;
  lines: Text[];
}
