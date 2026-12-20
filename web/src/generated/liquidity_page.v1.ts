// Code generated from contracts/, DO NOT EDIT.
/* eslint-disable */

export type Id = string;
/**
 * An RFC 3339 time with any offset.
 */
export type Timestamp = string;
export type Day = string;
export type Text = string;
/**
 * @minItems 2
 */
export type Point = never[];

/**
 * View model of the liquidity page: a first screen (state word, one-line verdict, three evidence cards) and five question blocks. Every chart has the one Chart shape; amounts are in 亿美元, rates in percent, spreads in basis points. Every window of a chart is computed by the builder; the front end only switches between them.
 */
export interface LiquidityPage {
  schema: "liquidity_page";
  schema_version: 1;
  run_id: Id;
  built_at: Timestamp;
  day: Day;
  title: Text;
  hero: Hero;
  /**
   * @minItems 5
   * @maxItems 5
   */
  questions: [Question, Question, Question, Question, Question];
  indicators?: Indicator[];
}
export interface Hero {
  state: Text;
  headline: Text;
  /**
   * @minItems 3
   * @maxItems 3
   */
  cards: [Card, Card, Card];
  footer: Text;
}
export interface Card {
  kind: "quantity" | "price" | "spread";
  title: Text;
  value: Text;
  note?: Text;
  day: Day | null;
  spark: Point[];
}
export interface Question {
  id: "q1" | "q2" | "q3" | "q4" | "q5";
  title: Text;
  summary: Text;
  charts: ChartSet[];
  calendar?: CalendarItem[];
}
export interface ChartSet {
  id: "a1" | "a2" | "b1" | "b2" | "c" | "d1" | "d2";
  title: Text;
  shape: "stack_area" | "line" | "waterfall" | "bars";
  default_window: "1y" | "2y" | "5y" | "all";
  windows: {
    "1y"?: Chart;
    "2y"?: Chart;
    "5y"?: Chart;
    all?: Chart;
  };
}
export interface Chart {
  unit: "亿美元" | "%" | "bp" | "指数点";
  series: Series[];
  bands: Band[];
  ref_lines: RefLine[];
  markers: Marker[];
  shade_days: Shade[];
  summary: string;
  evidence: Evidence[];
  gaps?: Gap[];
}
export interface Series {
  key: string;
  label: Text;
  points: Point[];
  note?: Text;
}
export interface Band {
  from: number;
  to: number;
  label: Text;
  kind?: "abundant" | "transition" | "ample" | "tight" | "scarce";
}
export interface RefLine {
  value: number;
  label: Text;
  source: string;
}
export interface Marker {
  day: Day;
  value: number;
  text: Text;
  kind: "high" | "low" | "now" | "event";
  series?: string;
}
export interface Shade {
  day: Day;
  kind: "month_end" | "quarter_end" | "tax_day";
}
export interface Evidence {
  series: string;
  day: Day;
  value: number;
}
export interface Gap {
  from: Day;
  to: Day;
  label: Text;
}
export interface CalendarItem {
  day: Day;
  kind: "month_end" | "quarter_end" | "tax_day" | "event";
  text: Text;
}
export interface Indicator {
  name: Text;
  code: Text;
  value: Text;
  day: Day | null;
  change?: Text;
  spark: Point[];
}
