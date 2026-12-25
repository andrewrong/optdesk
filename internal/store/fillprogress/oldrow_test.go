package fillprogress_test

import (
	"encoding/csv"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
)

// oldRow reads the row of a subject from the sample of rows stored before the records of the empty answers.
func oldRow(t *testing.T, subject string) fillprogress.Progress {
	t.Helper()
	f, err := os.Open("testdata/fill_progress_old_rows.txt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	r := csv.NewReader(f)
	r.Comma = '\t'
	records, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records[1:] {
		col := map[string]string{}
		for i, name := range records[0] {
			if record[i] != "NULL" {
				col[name] = record[i]
			}
		}
		if col["subject_key"] != subject {
			continue
		}
		number := func(name string) int {
			n, err := strconv.Atoi(col[name])
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		moment := func(name string) time.Time {
			if col[name] == "" {
				return time.Time{}
			}
			m, err := time.Parse("2006-01-02 15:04:05.999999-07", col[name])
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		var skipped []contracts.Day
		if list := strings.Trim(col["skipped"], "{}"); list != "" {
			for d := range strings.SplitSeq(list, ",") {
				skipped = append(skipped, contracts.Day(d))
			}
		}
		return fillprogress.Progress{
			DatasetID: col["dataset_id"], SubjectKey: subject,
			StartDay: contracts.Day(col["start_day"]), DoneThrough: contracts.Day(col["done_through"]),
			GapFrom: contracts.Day(col["gap_from"]), EmptyTries: number("empty_tries"),
			EmptyDay: contracts.Day(col["empty_day"]), EmptyThrough: contracts.Day(col["empty_through"]),
			Skipped: skipped, TriedThrough: contracts.Day(col["tried_through"]),
			LastTryAt: moment("last_try_at"), NextTryAt: moment("next_try_at"), FailCount: number("fail_count"),
			LastError: col["last_error"], UpdatedAt: moment("updated_at"),
		}
	}
	t.Fatalf("no sample row for %s", subject)
	return fillprogress.Progress{}
}

// weekdays returns the Mondays to Fridays from from through to.
func weekdays(t *testing.T, from, to contracts.Day) []contracts.Day {
	t.Helper()
	first, err := time.Parse(time.DateOnly, string(from))
	if err != nil {
		t.Fatal(err)
	}
	var out []contracts.Day
	for d := first; contracts.Day(d.Format(time.DateOnly)) <= to; d = d.AddDate(0, 0, 1) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			out = append(out, contracts.Day(d.Format(time.DateOnly)))
		}
	}
	return out
}

func TestPlanReadsOldRowsOfTheSample(t *testing.T) {
	t.Parallel()
	// The sample was captured at this time, before the next try of 9501 (09:53:11 UTC).
	captured := time.Date(2026, 12, 25, 9, 17, 1, 0, time.UTC)
	cases := []struct {
		name    string
		subject string
		old     fillprogress.Range // the gap the row counted an empty answer for
		oldDays []contracts.Day
		unknown contracts.Day // a later day without a value and without a record
		// after is a time of the same UTC day after the next try of the row.
		after time.Time
	}{
		{
			name: "6981", subject: "market.iv_ibkr|underlying|6981",
			old:     fillprogress.Range{From: "2026-02-19", To: "2026-02-25"},
			oldDays: []contracts.Day{"2026-02-19", "2026-02-20", "2026-02-23", "2026-02-24", "2026-02-25"},
			unknown: "2026-06-25", after: captured.Add(time.Hour),
		},
		{
			name: "9501 with a failure", subject: "market.iv_ibkr|underlying|9501",
			old: fillprogress.Range{From: "2026-08-14", To: "2026-08-26"},
			oldDays: []contracts.Day{"2026-08-14", "2026-08-17", "2026-08-18", "2026-08-19", "2026-08-20",
				"2026-08-21", "2026-08-24", "2026-08-25", "2026-08-26"},
			unknown: "2026-09-09", after: time.Date(2026, 12, 25, 9, 53, 12, 0, time.UTC),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := oldRow(t, c.subject)
			expected := weekdays(t, p.StartDay, "2026-12-23")
			valued := slices.DeleteFunc(slices.Clone(expected), func(d contracts.Day) bool {
				return slices.Contains(p.Skipped, d) || slices.Contains(c.oldDays, d) || d == c.unknown
			})
			unknown := fillprogress.Range{From: c.unknown, To: c.unknown}

			p, got := fillprogress.Plan(p, expected, valued, captured)
			wantRanges(t, got, unknown)
			p = fillprogress.Answered(p, got, valued, captured)
			p, got = fillprogress.Plan(p, expected, valued, c.after)
			wantRanges(t, got)

			next := time.Date(2026, 12, 26, 9, 17, 1, 0, time.UTC)
			p, got = fillprogress.Plan(p, expected, valued, next)
			wantRanges(t, got, c.old, unknown)
			p = fillprogress.Answered(p, got, valued, next)
			p, got = fillprogress.Plan(p, expected, valued, next)
			wantRanges(t, got)
			for _, d := range append(slices.Clone(c.oldDays), c.unknown) {
				if !slices.Contains(p.Skipped, d) {
					t.Errorf("%s is not skipped after its second empty answer: %v", d, p.Skipped)
				}
			}
			if p.GapFrom != "" || p.DoneThrough != "2026-12-23" {
				t.Errorf("progress = %+v, want no gap and done through 2026-12-23", p)
			}
		})
	}
}
