package fundamental

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// latestQuarterReader is the method the pages take through their own interface.
type latestQuarterReader interface {
	LatestQuarterFiled(ctx context.Context, source string, subjects []string, cutoff contracts.Day) (map[string]contracts.Day, error)
}

// covers: A5
func TestLatestQuarterFiledReadsAllSubjectsAtOnce(t *testing.T) {
	t.Parallel()
	db := newFake()
	s := &factStore{db: db}
	r, ok := any(s).(latestQuarterReader)
	if !ok {
		t.Fatal("the fact store has no LatestQuarterFiled")
	}
	row := func(subject, doc, form, filed string) contracts.FundamentalFact {
		f := fact(doc, "Assets", "", "2024-12-31", filed)
		f.Subject, f.Form = subject, form
		return f
	}
	if err := s.InsertFacts(context.Background(), []contracts.FundamentalFact{
		row("cik:0000000001", "a1", "10-K", "2025-02-01"),
		row("cik:0000000001", "a2", "10-Q", "2025-05-02"),
		row("cik:0000000001", "a3", "8-K", "2025-06-01"),
		row("cik:0000000001", "a4", "submissions", "2025-06-20"),
		row("cik:0000000001", "a5", "10-Q", "2025-08-01"), // after the cutoff
		row("cik:0000000002", "b1", "10-K", "2025-03-03"),
		row("cik:0000000003", "c1", "20-F", "2025-04-04"),
		row("cik:0000000004", "d1", "10-Q", "2025-04-04"), // not asked
	}); err != nil {
		t.Fatal(err)
	}
	subjects := []string{"cik:0000000001", "cik:0000000002", "cik:0000000003"}
	got, err := r.LatestQuarterFiled(context.Background(), "sec", subjects, "2025-06-30")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]contracts.Day{"cik:0000000001": "2025-05-02", "cik:0000000002": "2025-03-03"}
	if !maps.Equal(got, want) || db.selects != 1 {
		t.Errorf("got %v in %d reads, want %v in one", got, db.selects, want)
	}
	db.failed = errors.New("down")
	if _, err := r.LatestQuarterFiled(context.Background(), "sec", subjects, "2025-06-30"); err == nil {
		t.Error("a failed read gave no error")
	}
}
