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
