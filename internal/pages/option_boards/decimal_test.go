package option_boards

import "testing"

func TestShiftPercent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
		bad      bool
	}{
		{in: "0.123456", want: "12.3456%"},
		{in: "0.38", want: "38%"},
		{in: "0.5", want: "50%"},
		{in: "0.05", want: "5%"},
		{in: "1", want: "100%"},
		{in: "-0.15", want: "-15%"},
		{in: "0.000", want: "0.0%"},
		{in: "-0.00", want: "0%"},
		{in: "abc", bad: true},
		{in: "1e-3", bad: true},
		{in: "", bad: true},
		{in: ".5", bad: true},
		{in: "1/2", bad: true},
	}
	for _, c := range cases {
		got, err := shiftPercent(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("shiftPercent(%q) = %q, want an error", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("shiftPercent(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

func TestSignedText(t *testing.T) {
	t.Parallel()
	if got := signedText("-0.15"); got != "−0.15" {
		t.Errorf("got %q", got)
	}
	if got := signedText("0.15"); got != "0.15" {
		t.Errorf("got %q", got)
	}
}

func TestCompareDecimal(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b string
		want int
	}{
		{"9.5", "10", -1},
		{"10", "9.5", 1},
		{"62", "62.0", 0},
		{"62.50", "62.5", 0},
		{"-1", "1", -1},
		{"-2", "-10", 1},
		{"-0", "0", 0},
		{"007", "7", 0},
		{"0.25", "0.3", -1},
	}
	for _, c := range cases {
		got, err := compareDecimal(c.a, c.b)
		if err != nil || got != c.want {
			t.Errorf("compareDecimal(%q, %q) = %d, %v; want %d", c.a, c.b, got, err, c.want)
		}
	}
	if _, err := compareDecimal("abc", "1"); err == nil {
		t.Error("want an error for abc")
	}
}

func TestMonthDayAndWeekday(t *testing.T) {
	t.Parallel()
	md, err := monthDay("2026-11-13")
	if err != nil || md != "11-13" {
		t.Errorf("monthDay = %q, %v", md, err)
	}
	wd, err := weekdayText("2026-11-13")
	if err != nil || wd != "Fri" {
		t.Errorf("weekdayText = %q, %v", wd, err)
	}
	if wd, _ := weekdayText("2026-11-15"); wd != "Sun" {
		t.Errorf("sunday = %q", wd)
	}
	if _, err := monthDay("2026-13-01"); err == nil {
		t.Error("want an error")
	}
}

func TestDaysBack(t *testing.T) {
	t.Parallel()
	got, err := daysBack("2026-03-02", 3)
	if err != nil || got != "2026-02-27" {
		t.Errorf("daysBack = %q, %v", got, err)
	}
}
