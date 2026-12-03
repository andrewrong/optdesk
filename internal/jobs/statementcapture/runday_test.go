package statementcapture

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/flexsection"
)

// storedBy is the section store as it stands at the clock's now: a row recorded later is not there yet.
type storedBy struct {
	*fakeSections
	clk clockwork.Clock
}

func (s storedBy) Rows(ctx context.Context, alias, section string) ([]flexsection.Row, error) {
	all, err := s.fakeSections.Rows(ctx, alias, section)
	var out []flexsection.Row
	for _, r := range all {
		if !r.RecordedAt.After(s.clk.Now()) {
			out = append(out, r)
		}
	}
	return out, err
}

func newYork(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// TestStatementCaptureWritesRunDayStatement runs the job for run day D at its own slot (the XNYS close of D plus the
// manifest offset). The Flex statement of D is stored by option_ledger the next morning, inside the ledger's window
// (05:00 to 05:30 New York); the run of D must already see it and write the capture of D.
func TestStatementCaptureWritesRunDayStatement(t *testing.T) {
	t.Parallel()
	ny := newYork(t)
	r := newRig()
	prevStored := time.Date(2026, 11, 5, 5, 20, 0, 0, ny)
	dayStored := time.Date(2026, 11, 6, 5, 20, 0, 0, ny)
	r.seed("kid", "20261104")
	r.seed("kid", "20261105")
	for _, sec := range []string{sectionPosition, sectionEquity, sectionNAV} {
		rows := r.sec.rows["kid|"+sec]
		for i := range rows {
			rows[i].RecordedAt = prevStored
			if strings.HasPrefix(rows[i].RowKey, "20261105") {
				rows[i].RecordedAt = dayStored
			}
		}
	}
	clk := clockwork.NewFakeClock()
	j, err := newJob(Config{Aliases: []string{"kid"}, Sections: storedBy{r.sec, clk}, Account: r.acc, Marks: r.mk,
		Calendar: r.cal, Clock: clk}, slog.New(slog.NewTextHandler(r.log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, off := j.Schedule()
	slot := time.Date(2026, 11, 5, 16, 0, 0, 0, ny).Add(off)
	clk.Advance(slot.Sub(clk.Now()))

	res := j.Run(context.Background(), "2026-11-05", nil)

	c, ok := r.acc.captures["kid:2026-11-05:flex"]
	if !ok {
		t.Fatalf("run of 2026-11-05 at its slot %v wrote %v, want the capture of 2026-11-05 (stored %v)", slot, r.acc.order, dayStored)
	}
	if c.SessionDay != "2026-11-05" || len(c.Positions) != 2 || len(c.Values) != 2 || c.Values[0].Value != "12345.67" {
		t.Fatalf("capture %+v", c)
	}
	if res.Err != nil || res.Usable < 1 {
		t.Fatalf("result %+v", res)
	}
}

// TestStatementAliasWithoutRunDayStatementFails: a statement alias (no gateway) whose run day is a session day and
// has no EquitySummaryByReportDateInBase row of that day fails the run with a Retryable error naming the alias and
// the day and no value; the older days it has are still written.
func TestStatementAliasWithoutRunDayStatementFails(t *testing.T) {
	t.Parallel()
	r := newRig()
	r.seed("kid", "20261104")
	r.seed("wife", "20261105")
	res := r.run(t, []string{"kid", "wife"}, "2026-11-05")
	if res.Err == nil {
		t.Fatalf("run without the statement of kid on 2026-11-05 did not fail: %+v", res)
	}
	if res.Err.Kind() != contracts.Retryable {
		t.Errorf("kind %v, want Retryable", res.Err.Kind())
	}
	txt := res.Err.Error()
	if !strings.Contains(txt, "kid") || !strings.Contains(txt, "2026-11-05") {
		t.Errorf("error text %q does not name the alias and the day", txt)
	}
	for _, v := range []string{"12345.67", "800.5", "52.25", "50.5", "0.9", "wife"} {
		if strings.Contains(txt, v) {
			t.Errorf("error text %q holds %q", txt, v)
		}
	}
	if _, ok := r.acc.captures["kid:2026-11-04:flex"]; !ok {
		t.Errorf("older day of kid not written: %v", r.acc.order)
	}
	if _, ok := r.acc.captures["wife:2026-11-05:flex"]; !ok {
		t.Errorf("wife not written: %v", r.acc.order)
	}
}

// TestGatewayAndFlatDayDoNotFail: a gateway alias without Flex rows of the run day and a statement alias with an
// equity row but no position row (a flat day) do not fail the run; a statement alias that has nothing of the run
// day does, and the error names it alone.
func TestGatewayAndFlatDayDoNotFail(t *testing.T) {
	t.Parallel()
	const day = "2026-11-05"
	flat := func(r *rig) {
		r.seed("flatacct", "20261104")
		r.sec.add("flatacct", sectionEquity, "20261105", attrs{"reportDate": "20261105", "total": "777.25", "cash": "777.25"}, recorded)
	}
	cases := []struct {
		name    string
		aliases []string
		seed    func(*rig)
		fail    string
	}{
		{name: "gateway alias without run day rows", aliases: []string{"gwacct"},
			seed: func(r *rig) { r.seed("gwacct", "20261104") }},
		{name: "gateway alias with no flex at all", aliases: []string{"gwacct"}, seed: func(*rig) {}},
		{name: "statement alias on a flat day", aliases: []string{"flatacct"}, seed: flat},
		{name: "only the missing statement alias fails", aliases: []string{"gwacct", "flatacct", "goneacct"},
			seed: func(r *rig) { r.seed("gwacct", "20261104"); flat(r); r.seed("goneacct", "20261104") }, fail: "goneacct"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig()
			tc.seed(r)
			j, err := newJob(Config{Aliases: tc.aliases, Gateway: []string{"gwacct"}, Existing: heldDays{},
				Sections: r.sec, Account: r.acc, Marks: r.mk, Calendar: r.cal,
				Clock: clockwork.NewFakeClockAt(time.Date(2026, 11, 6, 11, 0, 0, 0, time.UTC))},
				slog.New(slog.NewTextHandler(r.log, nil)))
			if err != nil {
				t.Fatal(err)
			}
			res := j.Run(context.Background(), day, nil)
			if _, ok := r.acc.captures["flatacct:"+day+":flex"]; ok {
				t.Errorf("flat day wrote a capture")
			}
			if tc.fail == "" {
				if res.Err != nil {
					t.Fatalf("run failed: %v", res.Err)
				}
				return
			}
			if res.Err == nil {
				t.Fatalf("run without the statement of %s did not fail", tc.fail)
			}
			txt := res.Err.Error()
			if !strings.Contains(txt, tc.fail) || !strings.Contains(txt, day) || strings.Contains(txt, "gwacct") ||
				strings.Contains(txt, "flatacct") || strings.Contains(txt, "777.25") {
				t.Fatalf("error text %q, want only %s and %s", txt, tc.fail, day)
			}
		})
	}
}
