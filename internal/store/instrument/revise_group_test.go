package instrument

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/openquote"
)

const (
	osiA450 = "SPY   261218C00450000"
	osiA430 = "SPY   261218C00430000"
	osiA440 = "SPY   261218C00440000"
	osiA460 = "SPY   261218C00460000"
	osiA470 = "SPY   261218C00470000"
)

func TestReviseGroupClosesEveryOsiBeforeInsertingAny(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.answer = func(sql string, _ []any, scan func(scanner) error) (bool, error) {
		if sql == closeGroupTermsSQL {
			return true, scan(valsScanner{"C", "USD", "2026-12-18", "american", "physical", "2026-11-01"})
		}
		return false, nil
	}
	revs := []openquote.OptionTermsRevision{
		{InstrumentID: 1, Strike: "460", Multiplier: "100", OSI: osiA460, Day: "2026-12-05", Reason: "r"},
		{InstrumentID: 2, Strike: "470", Multiplier: "100", OSI: osiA470, Day: "2026-12-05", Reason: "r"},
	}
	changed, err := (&instrumentStore{db: f}).ReviseGroupTerms(context.Background(), revs)
	if err != nil || !slices.Equal(changed, []int64{1, 2}) {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	want := []string{closeGroupTermsSQL, closeGroupTermsSQL, closeOldOSISQL, insertNewOSISQL, insertNewOSISQL,
		insertRevisedTermsSQL, insertExclusionSQL, insertRevisedTermsSQL, insertExclusionSQL}
	if !slices.Equal(f.stmts, want) {
		t.Fatalf("statements %v: want all old osi closed before any new one is inserted", f.stmts)
	}
	if !slices.Equal(f.events, []string{"begin", "commit"}) {
		t.Fatalf("events %v: want one transaction", f.events)
	}
}

func TestReviseGroupUnchangedWritesNothing(t *testing.T) {
	t.Parallel()
	f := newFake()
	changed, err := (&instrumentStore{db: f}).ReviseGroupTerms(context.Background(),
		[]openquote.OptionTermsRevision{{InstrumentID: 1, Strike: "460", Multiplier: "100", OSI: osiA460, Day: "2026-12-05", Reason: "r"}})
	if err != nil || len(changed) != 0 {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if !slices.Equal(f.stmts, []string{closeGroupTermsSQL}) {
		t.Fatalf("statements %v", f.stmts)
	}
}
