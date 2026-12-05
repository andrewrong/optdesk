package instrument

import (
	"context"
	"testing"
)

func TestCaptureExclusions(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.rows = [][]any{{int64(5), "2026-11-24", "terms_changed"}, {int64(9), "2026-12-01", "terms_changed"}}
	got, err := (&exclusionStore{db: f}).CaptureExclusions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].InstrumentID != 5 || got[0].FromSessionDay != "2026-11-24" || got[1].Reason != "terms_changed" {
		t.Fatalf("got %+v", got)
	}
}
