package accountcapture_test

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/jobs/accountcapture"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

type xnys struct{ completeness.WeekdayCalendar }

// The job is built only to read its plan; no reader, writer or clock method is called.
type (
	planReader struct{ broker.AccountReader }
	planWriter struct{ store.AccountWriter }
	planClock  struct{}
)

func (planClock) Now() time.Time { return time.Date(2026, 12, 3, 22, 0, 0, 0, time.UTC) }

func TestAccountContractIsPresentOnly(t *testing.T) {
	t.Parallel()
	c, err := accountcapture.Contract(xnys{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("contract does not validate: %v", err)
	}
	if c.Dataset != "account.capture" {
		t.Fatalf("dataset %q, want account.capture", c.Dataset)
	}
	if _, ok := c.Expected.Start.Time(); !ok {
		t.Fatalf("start day %q is not a day", c.Expected.Start)
	}
	if c.Fetch.Backfillable {
		t.Fatal("the gateway gives only the present account: the contract must not be backfillable")
	}
	if c.Class != completeness.ClassGatewaySnap {
		t.Fatalf("class %q, want %q", c.Class, completeness.ClassGatewaySnap)
	}
	job, err := accountcapture.New(accountcapture.Config{Main: "main", Readers: map[string]broker.AccountReader{"main": planReader{}},
		Writer: planWriter{}, Clock: planClock{}})
	if err != nil {
		t.Fatal(err)
	}
	keys, _, err := job.Plan(t.Context(), "2026-12-03")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Expected.Subjects) != len(keys) {
		t.Fatalf("subjects %+v, want the planned keys %+v", c.Expected.Subjects, keys)
	}
	for i, k := range keys {
		if k.DatasetID != c.Dataset || k.SubjectKey != c.Expected.Subjects[i].ID {
			t.Fatalf("subject %q, want the planned key %+v", c.Expected.Subjects[i].ID, k)
		}
	}
	// A valid row of any source completes the key: a Flex row of a day the gateway missed counts.
	key := completeness.Key{Dataset: c.Dataset, Subject: c.Expected.Subjects[0].ID, Day: c.Expected.Start}
	flex := completeness.Stored{Key: key, Source: "ibkr_flex", FetchedAt: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC),
		Status: completeness.StatusOK, Value: "1"}
	if gaps := completeness.Gaps(c, c.Expected.Start, []completeness.Stored{flex}); len(gaps) != 0 {
		t.Fatalf("a Flex row left gaps %+v", gaps)
	}
}
