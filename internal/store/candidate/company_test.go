package candidate

import (
	"context"
	"slices"
	"testing"
	"time"
)

// companyDB answers the run query with run and the company query with no row, and keeps the arguments.
type companyDB struct {
	fakeDB
	run  string
	args [][]any
}

func (f *companyDB) Select(_ context.Context, sql string, args []any, scan func(scanner) error) error {
	f.args = append(f.args, args)
	if sql == runOfSQL && f.run != "" {
		return scan(argScanner([]any{f.run}))
	}
	return nil
}

func TestCompanyCandidatesReadsOneRun(t *testing.T) {
	t.Parallel()
	db := &companyDB{run: "r2"}
	rows, ran, err := (&Store{db: db}).CompanyCandidates(context.Background(), "2026-11-06", "short_put", "USD", []int{7, 8})
	if err != nil || !ran || rows == nil || len(rows) != 0 {
		t.Fatalf("rows %v ran %v err %v", rows, ran, err)
	}
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	got := db.args[1]
	if got[0] != day || got[2] != "r2" || !slices.Equal(got[3].([]int), []int{7, 8}) {
		t.Errorf("company query args %v", got)
	}
}

func TestCompanyCandidatesDayWithoutRun(t *testing.T) {
	t.Parallel()
	db := &companyDB{}
	_, ran, err := (&Store{db: db}).CompanyCandidates(context.Background(), "2026-11-06", "short_put", "USD", []int{7})
	if err != nil || ran || len(db.args) != 1 {
		t.Errorf("ran %v err %v queries %d", ran, err, len(db.args))
	}
}
