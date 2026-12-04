package fxrefresh_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

type xnys struct{ completeness.WeekdayCalendar }

func TestFxContractValidates(t *testing.T) {
	t.Parallel()
	c, err := fxrefresh.Contract(xnys{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("contract does not validate: %v", err)
	}
	if c.Dataset != "obs.fx_rate" {
		t.Fatalf("dataset %q, want obs.fx_rate", c.Dataset)
	}
	if _, ok := c.Expected.Start.Time(); !ok {
		t.Fatalf("start day %q is not a day", c.Expected.Start)
	}
	if _, ok := c.Expected.Calendar.(xnys); !ok {
		t.Fatalf("calendar %T, want the XNYS sessions given", c.Expected.Calendar)
	}
	if c.Expected.Frequency != completeness.Daily || !c.Fetch.Backfillable {
		t.Fatalf("frequency %q backfillable %v, want a daily backfillable series", c.Expected.Frequency, c.Fetch.Backfillable)
	}
}

// covers: A3
func TestFxContractSubjectMatchesRunKey(t *testing.T) {
	t.Parallel()
	c, err := fxrefresh.Contract(xnys{})
	if err != nil {
		t.Fatal(err)
	}
	// The run key subject of fx_refresh is the pair "USDJPY"; a stored row is written under it.
	if len(c.Expected.Subjects) != 1 || c.Expected.Subjects[0].ID != "USDJPY" {
		t.Fatalf("subjects %+v, want the run key USDJPY only", c.Expected.Subjects)
	}
}
