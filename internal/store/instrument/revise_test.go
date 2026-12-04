package instrument

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/openquote"
)

func reviseFake(current bool) *fakeDB {
	f := newFake()
	f.answer = func(sql string, _ []any, scan func(scanner) error) (bool, error) {
		if sql == closeTermsSQL && current {
			return true, scan(valsScanner{"C", "USD", "2026-12-18", "american", "physical"})
		}
		return false, nil
	}
	return f
}

func TestReconcileTermsChangeAddsVersion(t *testing.T) { // covers: A3
	t.Parallel()
	f := reviseFake(true)
	changed, err := (&instrumentStore{db: f}).ReviseOptionTerms(context.Background(),
		openquote.OptionTermsRevision{InstrumentID: 7, Strike: "690", Multiplier: "100", Day: "2026-11-24", Reason: "terms changed"})
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	want := []string{closeTermsSQL, insertRevisedTermsSQL, insertExclusionSQL}
	if !slices.Equal(f.stmts, want) {
		t.Fatalf("statements %v, want the old version closed, the new one inserted, the exclusion written", f.stmts)
	}
	if !slices.Equal(f.events, []string{"begin", "commit"}) {
		t.Fatalf("events %v: want one transaction", f.events)
	}
	ins := f.args[1]
	if ins[0] != int64(7) || ins[1] != "C" || ins[2] != "690" || ins[3] != "USD" || ins[4] != "100" || ins[5] != "2026-12-18" ||
		ins[6] != "american" || ins[7] != "physical" {
		t.Fatalf("new version args %v: want the old right, currency, expiry, style and settlement with the new strike", ins)
	}
	if ex := f.args[2]; ex[0] != int64(7) || ex[1] != "2026-11-24" || ex[2] != "terms changed" {
		t.Fatalf("exclusion args %v", ex)
	}
}

func TestReviseUnchangedTermsWritesNothing(t *testing.T) {
	t.Parallel()
	f := reviseFake(false) // the close matches no row: the terms are already the revision's
	changed, err := (&instrumentStore{db: f}).ReviseOptionTerms(context.Background(),
		openquote.OptionTermsRevision{InstrumentID: 7, Strike: "690", Multiplier: "100", Day: "2026-11-24", Reason: "r"})
	if err != nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if !slices.Equal(f.stmts, []string{closeTermsSQL}) {
		t.Fatalf("statements %v", f.stmts)
	}
}
