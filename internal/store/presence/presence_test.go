package presence_test

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// rowsOf is the database under the reader for these tests: it holds the rows of the real tables by dataset, keyed by
// a word of the statement the reader sends (the name of the table it reads).
func rowsOf(byTable map[string][]presence.Row) presence.Rows {
	return func(_ context.Context, sql, _, _ string) ([]presence.Row, error) {
		for table, rows := range byTable {
			if strings.Contains(sql, table) {
				return rows, nil
			}
		}
		return nil, nil
	}
}

func TestLookupReportsSource(t *testing.T) {
	t.Parallel()
	r := presence.New(rowsOf(map[string][]presence.Row{
		"rd.price_bar_r1": {{Subject: "INTU", Day: "2026-11-02", Source: "ibkr", Value: "present"}},
		"rd.fx_rate_r1":   {{Subject: "USDJPY", Day: "2026-11-02", Source: "ibkr_midpoint", Value: "present"}},
	}))
	for _, tc := range []struct {
		name, dataset, subject string
		day                    completeness.ObservationDay
		wantPresent            bool
		wantSource             string
	}{
		{"bar present", "obs.price_bar", "INTU", "2026-11-02", true, "ibkr"},
		{"fx present", "obs.fx_rate", "USDJPY", "2026-11-02", true, "ibkr_midpoint"},
		{"bar other day", "obs.price_bar", "INTU", "2026-11-03", false, ""},
		{"bar other subject", "obs.price_bar", "AAPL", "2026-11-02", false, ""},
	} {
		got, err := r.Lookup(context.Background(), tc.dataset, tc.subject, tc.day)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got.Present != tc.wantPresent || got.Source != tc.wantSource {
			t.Errorf("%s: got %+v, want present=%v source=%q", tc.name, got, tc.wantPresent, tc.wantSource)
		}
	}
}

func TestRegisteredDatasets(t *testing.T) {
	t.Parallel()
	for _, ds := range []string{"obs.price_bar", "obs.fx_rate", "account.capture", "account.value", "obs.series_point"} {
		if !presence.Registered(ds) {
			t.Errorf("%s is not registered", ds)
		}
	}
	if presence.Registered("obs.unknown") {
		t.Error("obs.unknown is registered")
	}
}

// The days a series is stored without a value are served under a dataset of their own, never as usable rows.
func TestSeriesNoValueRowsAreRegisteredApart(t *testing.T) {
	t.Parallel()
	// covers: A1
	var asked string
	r := presence.New(func(_ context.Context, sql, _, _ string) ([]presence.Row, error) {
		asked = sql
		return []presence.Row{{Subject: "DGS10", Day: "2026-01-19", Source: "fred", Value: "no_value"}}, nil
	})
	if !r.Registered("obs.series_point.no_value") {
		t.Fatal("not registered")
	}
	got, err := r.View(t.Context(), "obs.series_point.no_value", "", "2026-01-15", "2026-01-21")
	if err != nil || len(got) != 1 || got[0].Key.Subject != "DGS10" || got[0].Key.Day != "2026-01-19" {
		t.Fatalf("view %+v, %v", got, err)
	}
	if !strings.Contains(asked, "status = 'no_value'") || !strings.Contains(asked, "rd.series_point_r1") {
		t.Fatalf("statement %s", asked)
	}
}
