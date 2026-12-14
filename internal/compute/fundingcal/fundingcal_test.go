package fundingcal_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/fundingcal"
	"github.com/andrewrong/optdesk/internal/compute/fundingcalapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// nyseClosed are the weekday closures of the NYSE in 2024-2028 as the test knows them, written
// by hand and independent of the code under test.
var nyseClosed = map[string]bool{
	"2024-12-25": true,
	"2025-01-01": true, "2025-01-09": true, "2025-01-20": true, "2025-02-17": true, "2025-04-18": true,
	"2025-05-26": true, "2025-06-19": true, "2025-07-04": true, "2025-09-01": true, "2025-11-27": true,
	"2025-12-25": true,
	"2026-01-01": true, "2026-01-19": true, "2026-02-16": true, "2026-04-03": true, "2026-05-25": true,
	"2026-06-19": true, "2026-07-03": true, "2026-09-07": true, "2026-11-26": true, "2026-12-25": true,
	"2027-01-01": true, "2027-01-18": true, "2027-02-15": true, "2027-03-26": true, "2027-05-31": true,
	"2027-06-18": true, "2027-07-05": true, "2027-09-06": true, "2027-11-25": true, "2027-12-24": true,
	"2028-01-17": true,
}

func isBD(d contracts.Day) bool {
	t, err := time.Parse("2006-01-02", string(d))
	if err != nil {
		return false
	}
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return false
	}
	return !nyseClosed[string(d)]
}

func labels(t *testing.T, r fundingcal.Rules, day string) []string {
	t.Helper()
	got, err := fundingcal.Labels(r, contracts.Day(day), isBD)
	if err != nil {
		t.Fatalf("Labels(%s): %v", day, err)
	}
	out := []string{}
	for _, l := range got {
		out = append(out, string(l))
	}
	return out
}

func defaultRules(t *testing.T) fundingcal.Rules {
	t.Helper()
	r, err := fundingcal.Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	return r
}

// base drops the near labels.
func base(ls []string) []string {
	out := []string{}
	for _, l := range ls {
		if len(l) < 5 || l[:5] != fundingcalapi.NearPrefix {
			out = append(out, l)
		}
	}
	return out
}

// covers: A1
func TestFundingCalendarGolden(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Days map[string][]string `json:"days"`
	}
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	r := defaultRules(t)
	for day, want := range g.Days {
		t.Run(day, func(t *testing.T) {
			got := base(labels(t, r, day))
			if !slices.Equal(got, want) {
				t.Fatalf("labels of %s = %v, want %v", day, got, want)
			}
		})
	}
}

// covers: A2
func TestFundingCalendarNear(t *testing.T) {
	t.Parallel()
	r := defaultRules(t)
	// 2025-09-15 is a Monday tax day and Treasury settlement; two business days either side.
	near := []string{"near_tax_day", "near_treasury_settlement"}
	cases := []struct {
		day  string
		want []string
	}{
		{"2025-09-10", nil}, // 3 business days before
		{"2025-09-11", near},
		{"2025-09-12", near},
		{"2025-09-13", near}, // Saturday, before the anchor
		{"2025-09-16", near},
		{"2025-09-17", near},
		{"2025-09-18", nil},
		// the tax day moved from Sunday 2025-06-15 to Monday 06-16: the Friday before is near.
		{"2025-06-13", near},
		// month end rolls back from Sunday 11-30 to Friday 11-28 (itself, no near label); treasury
		// settlement moves forward to Monday 12-01. 11-27 is closed.
		{"2025-11-28", []string{"near_treasury_settlement"}},
		{"2025-11-26", []string{"near_month_end", "near_treasury_settlement"}},
		{"2025-11-25", []string{"near_month_end"}},
		{"2025-11-24", nil},
	}
	for _, c := range cases {
		t.Run(c.day, func(t *testing.T) {
			var got []string
			for _, l := range labels(t, r, c.day) {
				if len(l) >= 5 && l[:5] == fundingcalapi.NearPrefix {
					got = append(got, l)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("near labels of %s = %v, want %v", c.day, got, c.want)
			}
		})
	}
}

// covers: A2
func TestFundingCalendarNearWindowFromRules(t *testing.T) {
	t.Parallel()
	r, err := fundingcal.Parse([]byte(`{"version":1,"near_business_days":1,"rules":[` +
		`{"label":"tax_day","months":[9],"day":15}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := labels(t, r, "2025-09-12"); !slices.Equal(got, []string{"near_tax_day"}) {
		t.Fatalf("2025-09-12 = %v, want near_tax_day", got)
	}
	if got := labels(t, r, "2025-09-11"); len(got) != 0 {
		t.Fatalf("2025-09-11 = %v, want none", got)
	}
}

// covers: A4
func TestPeriodEndRollsBack(t *testing.T) {
	t.Parallel()
	r := defaultRules(t)
	cases := []struct {
		day  string
		want []string
	}{
		// 2024-06-30 is a Sunday: the quarter end and month end belong to Friday 06-28, not 07-01.
		{"2024-06-28", []string{"month_end", "quarter_end"}},
		{"2024-07-01", []string{"treasury_settlement"}},
		// Saturday 2025-05-31 -> Friday 05-30.
		{"2025-05-30", []string{"month_end"}},
		// Sunday 2025-11-30 -> Friday 11-28 (11-27 is closed).
		{"2025-11-28", []string{"month_end"}},
		// year end 2023-12-31 is a Sunday -> Friday 12-29.
		{"2023-12-29", []string{"month_end", "quarter_end", "year_end"}},
		// a business-day period end stays put.
		{"2025-12-31", []string{"month_end", "quarter_end", "treasury_settlement", "year_end"}},
		// treasury settlement still moves forward: 2025-11-30 -> 12-01.
		{"2025-12-01", []string{"treasury_settlement"}},
	}
	for _, c := range cases {
		t.Run(c.day, func(t *testing.T) {
			got := base(labels(t, r, c.day))
			if !slices.Equal(got, c.want) && (len(got) != 0 || len(c.want) != 0) {
				t.Fatalf("labels of %s = %v, want %v", c.day, got, c.want)
			}
		})
	}
}
