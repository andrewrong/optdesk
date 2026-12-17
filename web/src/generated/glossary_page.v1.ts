// Code generated from contracts/, DO NOT EDIT.
/* eslint-disable */

export type Id = string;
/**
 * An RFC 3339 time with any offset.
 */
export type Timestamp = string;
export type Text = string;

/**
 * View model of the glossary page: the wording rules and the terms grouped by category, each with its spelling, Chinese name, full name, meaning and how optdesk uses it.
 */
export interface GlossaryPage {
  schema: "glossary_page";
  schema_version: 1;
  run_id: Id;
  built_at: Timestamp;
  title: Text;
  rules: Text[];
  groups: Group[];
}
export interface Group {
  category: Text;
  terms: Term[];
}
export interface Term {
  term: Text;
  zh: Text;
  full: Text;
  meaning: Text;
  usage: Text;
  keep_english: boolean;
}
