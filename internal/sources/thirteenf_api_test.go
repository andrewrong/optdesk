package sources_test

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/sources"
)

type fakeThirteenF struct{}

func (fakeThirteenF) ListFilings(context.Context, string) ([]sources.ThirteenFFiling, error) {
	return []sources.ThirteenFFiling{{Accession: "0001193125-26-463399", Form: "13F-HR"}}, nil
}

func (fakeThirteenF) FetchFiling(context.Context, string, string) (sources.ThirteenFDocument, error) {
	return sources.ThirteenFDocument{Rows: []sources.ThirteenFRow{{CUSIP: "023135106", OtherManagers: []int{4}}}}, nil
}

func TestThirteenFSourceContract(t *testing.T) {
	t.Parallel()
	newSource := sources.NewThirteenFFunc(func(sources.ThirteenFConfig) (sources.ThirteenFSource, error) { return fakeThirteenF{}, nil })
	src, err := newSource(sources.ThirteenFConfig{DataURL: "http://unused.invalid", ArchiveURL: "http://unused.invalid", UserAgent: "u"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := src.ListFilings(context.Background(), "1067983")
	if err != nil || len(list) != 1 {
		t.Fatalf("list %+v err %v", list, err)
	}
	doc, err := src.FetchFiling(context.Background(), "1067983", list[0].Accession)
	if err != nil || len(doc.Rows) != 1 || doc.Rows[0].OtherManagers[0] != 4 {
		t.Fatalf("doc %+v err %v", doc, err)
	}
}
