package setup

import "strings"

// tableWrite is a table a role may change and the operations it holds on it besides SELECT. A column-level grant
// (INSERT or UPDATE of named columns) counts as the operation. TRUNCATE is never listed: no role holds it.
type tableWrite struct {
	Table string // schema.table
	Ops   []string
}

// roleAccess is what one role may do: the tables it writes and the tables it reads.
type roleAccess struct {
	Writes []tableWrite
	Reads  []string // schema.table or schema.view, read only; its own Writes tables are readable without being listed
}

// accessRegistry declares, for every role of the table roles, the tables it writes (with the operations) and the
// tables it reads. It is the one place that says what the database grants to a role:
//
//   - TestRoleGrantsMatchRegistryPG compares it with has_table_privilege and has_schema_privilege in the migrated
//     database, so a missing or an extra privilege fails the test and names the role, the table and the privilege;
//   - TestWiredJobReadsAllowedPG (cmd/ot) runs the reads each wired job performs through its role.
//
// Rules. A table a role writes is readable by it without a listing in Reads; any other read is listed. USAGE on a
// schema is derived: a role has it on exactly the schemas of its tables. Writes stay narrow: an operation not listed
// is not granted.
//
// Adding a table or a read to a role means editing this registry first; the migration that grants it follows the
// registry, and the pg test fails until the two agree. Owner ot_owner owns every object and is not compared.
var accessRegistry = map[string]roleAccess{
	roleOwner: {},
	roleRunner: {
		Writes: cat(
			w("INSERT,UPDATE", "ops.capture_run", "ops.job_gap", "ops.scheduler_state", "ops.job_run", "ops.gateway_state",
				"ops.observation_raw", "ops.observation_attempt", "settings.job_request", "ops.fill_progress",
				"ops.work_item"),
			w("INSERT,UPDATE,DELETE", "ops.capture_expected_key", "ops.capture_present", "ops.dataset_window",
				"ops.reconcile_cursor", "ops.run_lease", "ops.option_run_reason"),
			w("INSERT,DELETE", "ops.scheduler_job"),
		),
		Reads: []string{
			"obs.series_definition", "obs.series_point", "obs.option_eod", "obs.quote_snapshot",
			"master.session_day", "master.instrument", "master.instrument_identifier",
			"settings.job_request_withdraw", "meta.goose_db_version",
			"rd.series_point_r1", "rd.option_eod_r1", "rd.quote_snapshot_r1", "rd.job_gap_r1", "rd.expectation_r1",
			"rd.rule_param_r1", "rd.option_exclusion_r1", "rd.underlying_r1", "rd.session_day_r1", "rd.job_request_r1",
			"rd.capture_run_r1", "rd.option_run_reason_r1", "rd.stock", "rd.option", "rd.option_day_r1", "rd.job_run_r1",
			"rd.job_usual_r1", "rd.observation_view_r1", "rd.price_bar_r1", "rd.fx_rate_r1", "rd.account_capture_r1",
			"rd.account_value_r1", "rd.vol_priority_r1", "rd.vol_source_day_r1", "rd.option_contract_r1",
			"rd.fill_progress_r1", "rd.reading_r1", "rd.work_item_r1",
		},
	},
	roleSeriesFred: {
		Writes: cat(
			w("INSERT", "obs.series_definition"),
			w("INSERT,UPDATE", "obs.series_point"),
			w("INSERT,UPDATE,DELETE", "obs.macro_event"),
			w("REFERENCES", "ops.capture_run"),
		),
		Reads: []string{"rd.series_point_r1"},
	},
	roleRoPages: {
		Reads: []string{
			"obs.macro_event",
			"rd.series_point_r1", "rd.option_eod_r1", "rd.quote_snapshot_r1", "rd.option_terms_r1", "rd.instrument_r1",
			"rd.instrument_spec_r1", "rd.instrument_identifier_r1",
			"rd.job_gap_r1", "rd.expectation_r1", "rd.reading_r1", "rd.reading_parameter_r1", "rd.fundamental_fact_r1",
			"rd.fundamental_fact_r2", "rd.option_candidate_r1", "rd.account_capture_r1", "rd.account_position_r1",
			"rd.account_value_r1", "rd.account_execution_r1", "rd.earnings_date_r1", "rd.dividend_expectation_r1",
			"rd.price_bar_r1", "rd.fx_rate_r1", "rd.flex_fetch_r1", "rd.flex_trade_row_r1", "rd.flex_section_row_r1",
			"rd.flex_section_status_r1", "rd.rule_param_r1", "rd.option_exclusion_r1", "rd.account_position_mark_r1",
			"rd.session_day_r1", "rd.option_open_r1", "rd.option_open_item_r1", "rd.underlying_r1", "rd.job_request_r1",
			"rd.capture_run_r1", "rd.option_run_reason_r1", "rd.session_hours_notice_r1", "rd.strategy_result_r1",
			"rd.stock", "rd.option", "rd.option_day_r1", "rd.coverage_day_r1", "rd.valuation_company_profile_r1",
			"rd.valuation_review_r1", "rd.valuation_r_version_r1", "rd.valuation_r_table_r1",
			"rd.valuation_margin_table_r1", "rd.option_conid_r1", "rd.base_fact_bars_r1", "rd.base_fact_option_r1",
			"rd.base_fact_other_r1", "rd.base_fact_account_r1", "rd.recon_latest_r1", "rd.job_run_r1", "rd.job_usual_r1",
			"rd.stock_id_r1", "rd.data_check_run_r1", "rd.data_finding_r1", "rd.gateway_state_r1",
			"rd.observation_view_r1", "rd.vol_priority_r1", "rd.vol_source_day_r1", "rd.option_capture_exclusion_r1",
			"rd.spot_price_r1", "rd.option_contract_r1", "rd.fill_progress_r1", "rd.master_filing_r1",
			"rd.work_item_r1",
			"rd.master_holding_r1",
		},
	},
	roleLoader: {
		Writes: w("INSERT,UPDATE", "master.session_day"),
		Reads:  []string{"rd.session_day_r1"},
	},
	roleOptionEod: {
		Writes: cat(
			w("INSERT,UPDATE", "obs.option_eod", "obs.option_day", "master.option_contract"),
			w("REFERENCES", "ops.capture_run"),
		),
		Reads: []string{"rd.option_contract_r1"},
	},
	roleQuoteSnapshot: {
		Writes: cat(
			w("INSERT", "obs.quote_snapshot"),
			w("INSERT,UPDATE", "obs.spot_price"),
			w("REFERENCES", "ops.capture_run"),
		),
	},
	roleMaster: {
		Writes: cat(
			w("INSERT,UPDATE", "master.instrument", "master.instrument_identifier", "master.option_terms", "master.stock",
				"master.issuer"),
			w("INSERT,DELETE", "master.session_hours_notice"),
			w("INSERT", "master.option_capture_exclusion"),
		),
		Reads: []string{"rd.session_hours_notice_r1"},
	},
	roleReadings: {
		Writes: cat(
			w("INSERT,UPDATE", "readings.reading"),
			w("INSERT,DELETE", "readings.reading_input", "readings.reading_input_key", "readings.reading_parameter"),
		),
		Reads: []string{"rd.reading_r1", "rd.reading_parameter_r1"},
	},
	roleAlerts: {Writes: w("INSERT", "alerts.sent")},
	roleFundamental: {
		Writes: cat(
			w("INSERT,UPDATE", "obs.fundamental_fact"),
			w("INSERT", "masters.filing", "masters.filing_manager", "masters.holding"),
		),
		Reads: []string{"rd.fundamental_fact_r1", "rd.fundamental_fact_r2"},
	},
	roleEvents: {
		Writes: w("INSERT,UPDATE", "obs.earnings_date", "obs.earnings_check", "obs.dividend_expectation", "obs.dividend_check"),
		Reads:  []string{"rd.earnings_date_r1", "rd.dividend_expectation_r1"},
	},
	roleCandidate: {
		Writes: w("INSERT", "candidates.option_candidate", "candidates.run_slot", "strategy.result"),
		Reads:  []string{"rd.option_candidate_r1", "rd.strategy_result_r1", "rd.instrument_r1"},
	},
	roleAccount: {
		Writes: w("INSERT", "account.capture", "account.position", "account.value", "account.execution"),
		Reads: []string{
			"rd.account_capture_r1", "rd.account_position_r1", "rd.account_value_r1", "rd.account_execution_r1",
		},
	},
	roleBar: {
		Writes: w("INSERT,UPDATE", "obs.price_bar", "obs.fx_rate"),
		Reads:  []string{"rd.price_bar_r1", "rd.fx_rate_r1"},
	},
	roleOptionLedger: {
		Writes: w("INSERT", "optionledger.flex_fetch", "optionledger.flex_trade_row", "optionledger.flex_section_row",
			"optionledger.flex_section_status"),
		Reads: []string{
			"rd.flex_fetch_r1", "rd.flex_trade_row_r1", "rd.flex_section_row_r1", "rd.flex_section_status_r1",
		},
	},
	roleSettings: {
		Writes: w("INSERT", "settings.rule_param", "settings.option_exclusion", "settings.underlying",
			"settings.job_request", "settings.job_request_withdraw", "valuation.company_profile", "valuation.review",
			"valuation.r_version", "valuation.r_table", "valuation.margin_table"),
		Reads: []string{
			"rd.rule_param_r1", "rd.option_exclusion_r1", "rd.underlying_r1", "rd.job_request_r1",
			"rd.valuation_company_profile_r1", "rd.valuation_review_r1", "rd.valuation_r_version_r1",
			"rd.valuation_r_table_r1", "rd.valuation_margin_table_r1",
		},
	},
	roleMark: {
		Writes: w("INSERT", "account.position_mark"),
		Reads:  []string{"rd.account_position_mark_r1"},
	},
	roleOptionOpen: {
		Writes: cat(
			w("INSERT,UPDATE", "obs.option_open", "obs.option_day", "master.option_contract", "master.option_list",
				"master.option_list_run", "master.option_listing"),
			w("INSERT", "plan.option_open_item"),
			w("INSERT,UPDATE,DELETE", "master.option_not_listed"),
		),
		Reads: []string{"rd.option_open_r1", "rd.option_open_item_r1", "rd.option_contract_r1"},
	},
	roleUnderlyingResolve: {
		Writes: w("INSERT", "settings.underlying"),
		Reads:  []string{"rd.underlying_r1"},
	},
	roleRecon: {Writes: w("INSERT", "recon.run", "recon.item")},
	roleDataCheck: {
		Writes: w("INSERT", "datacheck.run", "datacheck.finding", "datacheck.notice"),
		Reads: []string{
			"rd.coverage_day_r1", "rd.session_day_r1", "rd.reading_r1", "rd.option_open_r1", "rd.option_candidate_r1",
			"rd.rule_param_r1", "rd.option_exclusion_r1", "rd.job_gap_r1", "rd.data_check_run_r1", "rd.data_finding_r1",
			"rd.price_bar_r1", "rd.earnings_date_r1", "rd.vol_priority_r1", "rd.vol_source_day_r1",
			"rd.quote_snapshot_r1", "rd.option_eod_r1",
		},
	},
}

// w lists the tables with the comma-separated operations.
func w(ops string, tables ...string) []tableWrite {
	out := make([]tableWrite, len(tables))
	for i, t := range tables {
		out[i] = tableWrite{Table: t, Ops: strings.Split(ops, ",")}
	}
	return out
}

// cat joins groups of writes.
func cat(groups ...[]tableWrite) []tableWrite {
	var out []tableWrite
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}
