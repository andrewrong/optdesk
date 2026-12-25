//go:build pg

package fundamental

import (
	"context"
	"maps"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// The grouped read runs on PostgreSQL with the page role, over the view r1.
func TestPGLatestQuarterFiled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	open := func(role string) *factStore {
		s, err := Open(ctx, pgtest.ConnURL(t, name, role))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s.(*factStore)
	}
	writer := open("ot_w_fundamental")
	q := fact("a2", "Assets", "", "2025-03-31", "2025-05-02")
	q.Form = "10-Q"
	other := fact("a3", "Assets", "", "2025-03-31", "2025-06-01")
	other.Form = "8-K"
	if err := writer.InsertFacts(ctx, []contracts.FundamentalFact{fact("a1", "Assets", "", "2024-12-31", "2025-02-01"), q, other}); err != nil {
		t.Fatal(err)
	}
	r := open("ot_ro_pages")
	got, err := r.LatestQuarterFiled(ctx, "sec", []string{"cik:0000320193", "cik:0000000009"}, "2025-06-30")
	if err != nil || !maps.Equal(got, map[string]contracts.Day{"cik:0000320193": "2025-05-02"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}
