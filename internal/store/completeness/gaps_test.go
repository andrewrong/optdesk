package completeness_test

import (
	"testing"
	"time"

	c "github.com/andrewrong/optdesk/internal/store/completeness"
)

func dgs2() c.Contract {
	return c.Contract{
		Dataset:  "obs.series_point",
		Currency: c.USD,
		Scope:    c.ScopeMarket,
		Zone:     c.ZoneStorage,
		Class:    c.ClassFREDDaily,
		Fetch:    c.Fetch{Source: "fred", Backfillable: true},
		Expected: c.Expected{
			Calendar:  c.WeekdayCalendar{},
			Frequency: c.Daily,
			Start:     "2026-11-23",
			Subjects:  []c.Subject{{ID: "DGS2", Start: "2026-11-01"}},
		},
	}
}

func row(day string, status c.Status, value string, ev *c.Evidence) c.Stored {
	return c.Stored{
		Key:       c.Key{Dataset: "obs.series_point", Subject: "DGS2", Day: c.ObservationDay(day)},
		Source:    "fred",
		FetchedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Status:    status,
		Value:     value,
		Evidence:  ev,
	}
}

func days(gs []c.Gap) []string {
	out := []string{}
	for _, g := range gs {
		out = append(out, string(g.Key.Day))
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestExpectedMinusValid(t *testing.T) {
	t.Parallel()
	stored := []c.Stored{
		row("2026-11-23", c.StatusOK, "3.5", nil),
		row("2026-11-24", c.StatusOK, "3.5", nil),
		row("2026-11-25", c.StatusOK, "3.5", nil),
		row("2026-11-26", c.StatusOK, "3.5", nil),
		row("2026-11-27", c.StatusOK, "3.5", nil),
		row("2026-11-30", c.StatusOK, "3.5", nil),
	}
	// 11-26 is absent from the store
	have := append(append([]c.Stored{}, stored[:3]...), stored[4:]...)
	got := days(c.Gaps(dgs2(), "2026-11-30", have))
	if want := []string{"2026-11-26"}; !equal(got, want) {
		t.Fatalf("gaps = %v, want %v", got, want)
	}
}

func TestGapsPureFunction(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		stored []c.Stored
		want   []string
	}{
		{"empty store: every expected day", nil, []string{"2026-11-23", "2026-11-24", "2026-11-25"}},
		{"empty value is not valid", []c.Stored{row("2026-11-23", c.StatusOK, "", nil)}, []string{"2026-11-23", "2026-11-24", "2026-11-25"}},
		{"missing row is not valid", []c.Stored{row("2026-11-24", c.StatusMissing, "1", nil)}, []string{"2026-11-23", "2026-11-24", "2026-11-25"}},
		{"row before the start is ignored", []c.Stored{row("2026-11-20", c.StatusOK, "1", nil)}, []string{"2026-11-23", "2026-11-24", "2026-11-25"}},
		{"valid rows close their keys", []c.Stored{row("2026-11-23", c.StatusOK, "1", nil), row("2026-11-25", c.StatusOK, "1", nil)}, []string{"2026-11-24"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := append([]c.Stored(nil), tc.stored...)
			first := days(c.Gaps(dgs2(), "2026-11-25", in))
			second := days(c.Gaps(dgs2(), "2026-11-25", in))
			if !equal(first, tc.want) || !equal(first, second) {
				t.Fatalf("gaps = %v then %v, want %v", first, second, tc.want)
			}
		})
	}
}

func TestExpectedBounds(t *testing.T) {
	t.Parallel()
	con := dgs2()
	con.Expected.Subjects = []c.Subject{{ID: "A", Start: "2026-11-25", End: "2026-11-26"}, {ID: "B", Start: "2026-11-01"}}
	got := map[string]int{}
	for _, k := range c.ExpectedKeys(con, "2026-11-30") {
		got[k.Subject]++
	}
	if got["A"] != 2 || got["B"] != 6 {
		t.Fatalf("expected counts = %v, want A:2 (opened 11-25, closed 11-26) B:6 (from contract start)", got)
	}
}

func TestExpectedFrequencies(t *testing.T) {
	t.Parallel()
	weekly := dgs2()
	weekly.Expected.Frequency = c.Weekly
	monthly := dgs2()
	monthly.Expected.Frequency = c.Monthly
	monthly.Expected.Start = "2026-09-15"
	monthly.Expected.Subjects = []c.Subject{{ID: "JPN10Y", Start: "2026-01-01"}}
	tests := []struct {
		name string
		con  c.Contract
		want []string
	}{
		{"weekly is the last session of the week", weekly, []string{"2026-11-27", "2026-12-04"}},
		{"monthly is the first day of each month from the start", monthly, []string{"2026-10-01", "2026-11-01", "2026-12-01"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, k := range c.ExpectedKeys(tc.con, "2026-12-04") {
				got = append(got, string(k.Day))
			}
			if !equal(got, tc.want) {
				t.Fatalf("expected days = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAnySourceCompletesKey(t *testing.T) {
	t.Parallel()
	gw := row("2026-11-27", c.StatusMissing, "", nil)
	gw.Source = "ibkr_gateway"
	flex := row("2026-11-27", c.StatusOK, "10", nil)
	flex.Source = "ibkr_flex"
	con := dgs2()
	con.Expected.Start = "2026-11-27"
	if got := c.Gaps(con, "2026-11-27", []c.Stored{gw, flex}); len(got) != 0 {
		t.Fatalf("gaps = %v, want none when one source has a value", got)
	}
}

func TestDataDate(t *testing.T) {
	t.Parallel()
	vs := []c.ValidValue{{Key: c.Key{Day: "2026-11-24"}}, {Key: c.Key{Day: "2026-11-30"}}, {Key: c.Key{Day: "2026-11-26"}}}
	if got := c.DataDate(vs); got != "2026-11-30" {
		t.Fatalf("data date = %q", got)
	}
	if got := c.DataDate(nil); got != "" {
		t.Fatalf("data date of nothing = %q", got)
	}
}

func TestValidateRequiresStart(t *testing.T) {
	t.Parallel()
	con := dgs2()
	if err := con.Validate(); err != nil {
		t.Fatalf("valid contract: %v", err)
	}
	con.Expected.Start = ""
	if err := con.Validate(); err == nil {
		t.Fatal("a contract with no start day must be rejected")
	}
}
