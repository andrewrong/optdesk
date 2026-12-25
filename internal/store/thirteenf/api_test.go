package thirteenf_test

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

// fakeStore is an in-memory thirteenf.Store that keeps the promises of the interface used here.
type fakeStore struct{ docs []thirteenf.Document }

var _ thirteenf.Store = (*fakeStore)(nil)

func (f *fakeStore) SaveFiling(_ context.Context, doc thirteenf.Document) (bool, error) {
	for _, d := range f.docs {
		if d.Filing.CIK == doc.Filing.CIK && d.Filing.Accession == doc.Filing.Accession {
			return false, nil
		}
	}
	f.docs = append(f.docs, doc)
	return true, nil
}

func (f *fakeStore) Filings(_ context.Context, cik string, from contracts.Day) ([]thirteenf.Filing, error) {
	var out []thirteenf.Filing
	for _, d := range f.docs {
		if d.Filing.CIK == cik && d.Filing.Period >= from {
			out = append(out, d.Filing)
		}
	}
	return out, nil
}

func (f *fakeStore) Filing(_ context.Context, cik, accession string) (thirteenf.Document, bool, error) {
	for _, d := range f.docs {
		if d.Filing.CIK == cik && d.Filing.Accession == accession {
			return d, true, nil
		}
	}
	return thirteenf.Document{}, false, nil
}

func (f *fakeStore) FilingsOf(_ context.Context, ciks []string, from contracts.Day) ([]thirteenf.Document, error) {
	var out []thirteenf.Document
	for _, d := range f.docs {
		if slices.Contains(ciks, d.Filing.CIK) && d.Filing.Period >= from {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeStore) Close() error { return nil }

func TestStoreFromBothSides(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	doc := thirteenf.Document{
		Filing:   thirteenf.Filing{CIK: "1067983", Accession: "a-1", Period: "2026-09-30"},
		Holdings: []thirteenf.Holding{{CUSIP: "037833100"}},
	}
	var w thirteenf.Writer = &fakeStore{}
	for i, want := range []bool{true, false} {
		if saved, err := w.SaveFiling(ctx, doc); err != nil || saved != want {
			t.Fatalf("save %d = %v, %v, want %v", i, saved, err, want)
		}
	}
	var r thirteenf.Reader = w.(*fakeStore)
	got, err := r.Filings(ctx, "1067983", "2026-06-30")
	if err != nil || len(got) != 1 || got[0].Accession != "a-1" {
		t.Fatalf("filings = %+v, %v", got, err)
	}
	whole, found, err := r.Filing(ctx, "1067983", "a-1")
	if err != nil || !found || len(whole.Holdings) != 1 {
		t.Errorf("filing = %+v, %v, %v", whole, found, err)
	}
	var v thirteenf.ViewReader = w.(*fakeStore)
	if all, err := v.FilingsOf(ctx, []string{"1067983", "42"}, "2026-06-30"); err != nil || len(all) != 1 {
		t.Errorf("filings of many = %+v, %v", all, err)
	}
}
