package fxpairs

import (
	"testing"
	"time"
)

func et(t *testing.T, s string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFxStaleDay(t *testing.T) {
	t.Parallel()
	fri := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		rate time.Time
		now  string
		want bool
	}{
		{"saturday friday rate", fri, "2026-11-28 12:00", false},
		{"sunday evening friday rate", fri, "2026-11-29 18:00", false},
		{"monday early friday rate", fri, "2026-11-30 06:00", false},
		{"monday after open friday rate", fri, "2026-11-30 10:00", true},
		{"tuesday friday rate", fri, "2026-12-01 09:00", true},
		{"tuesday monday rate", time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), "2026-12-01 09:00", true},
		{"tuesday tuesday rate", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "2026-12-01 09:00", false},
		{"friday thursday rate", time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), "2026-11-27 10:00", true},
		// US holiday Monday (2026-09-07 Labor Day): no exemption.
		{"holiday monday friday rate", time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC), "2026-09-07 12:00", true},
		{"holiday monday early friday rate", time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC), "2026-09-07 08:00", false},
		// Thursday holiday (Thanksgiving): Thursday rate required on Thursday.
		{"thanksgiving wednesday rate", time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), "2026-11-26 12:00", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := FxStaleDay(tc.rate, et(t, tc.now)); got != tc.want {
				t.Fatalf("FxStaleDay = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDefaultAndLookup(t *testing.T) {
	t.Parallel()
	list := Default()
	if err := Validate(list); err != nil {
		t.Fatal(err)
	}
	if _, ok := ForCurrency(list, "JPY"); !ok {
		t.Fatal("JPY missing")
	}
	if _, ok := ForCurrency(list, "CNH"); ok {
		t.Fatal("CNH should be a gap")
	}
	if len(Intraday(list)) != 1 {
		t.Fatal("want one intraday pair")
	}
	bad := append(list, Pair{Pair: "usdcnh"})
	if Validate(bad) == nil {
		t.Fatal("want validation error")
	}
}
