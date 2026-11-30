package instrument

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func TestSelectNamedBranches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("stock", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.rows = [][]any{{int64(7), "stock", "B"}, {int64(3), "stock", "A"}}
		got, err := (&StockIDs{db: f}).StockIDs(ctx, []string{"A", "B"})
		if err != nil || len(got) != 2 || got[0].InstrumentID != 3 || f.selSQL[0] != stockIDsSQL {
			t.Fatalf("got %+v, %v, %v", got, err, f.selSQL)
		}
		_, err = (&StockIDs{db: noCallDB{t}}).StockIDs(ctx, make([]string, 501))
		if k, ok := kindOf(err); !ok || k != contracts.Permanent || !strings.Contains(err.Error(), "stock ids: 501 names, at most 500") {
			t.Fatalf("err %v", err)
		}
		_, err = (&StockIDs{db: noCallDB{t}}).StockIDs(ctx, []string{"A", ""})
		if k, ok := kindOf(err); !ok || k != contracts.Permanent || !strings.Contains(err.Error(), "stock ids: empty name") {
			t.Fatalf("err %v", err)
		}
		if _, err = (&StockIDs{db: failDB{}}).StockIDs(ctx, []string{"A"}); err == nil || !strings.Contains(err.Error(), "stock ids") {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("index", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.rows = [][]any{{int64(9), "index", "X"}, {int64(2), "index", "Y"}}
		got, err := (&IndexIDs{db: f}).IndexIDs(ctx, []string{"X", "Y"})
		if err != nil || len(got) != 2 || got[0].InstrumentID != 2 || f.selSQL[0] != indexIDsSQL {
			t.Fatalf("got %+v, %v, %v", got, err, f.selSQL)
		}
		_, err = (&IndexIDs{db: noCallDB{t}}).IndexIDs(ctx, make([]string, 501))
		if k, ok := kindOf(err); !ok || k != contracts.Permanent || !strings.Contains(err.Error(), "index ids: 501 names, at most 500") {
			t.Fatalf("err %v", err)
		}
		_, err = (&IndexIDs{db: noCallDB{t}}).IndexIDs(ctx, []string{""})
		if k, ok := kindOf(err); !ok || k != contracts.Permanent || !strings.Contains(err.Error(), "index ids: empty name") {
			t.Fatalf("err %v", err)
		}
		if k, ok := kindOf(func() error { _, e := (&IndexIDs{db: failDB{}}).IndexIDs(ctx, []string{"X"}); return e }()); !ok || k != contracts.Retryable {
			t.Fatalf("kind %v", k)
		}
	})
	t.Run("names", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.rows = [][]any{{int64(8), "stock", "B"}, {int64(1), "index", "A"}}
		got, err := (&instrumentNameStore{db: f}).InstrumentNames(ctx, []int64{8, 1})
		if err != nil || len(got) != 2 || got[0].InstrumentID != 1 || f.selSQL[0] != namesSQL {
			t.Fatalf("got %+v, %v, %v", got, err, f.selSQL)
		}
		_, err = (&instrumentNameStore{db: noCallDB{t}}).InstrumentNames(ctx, make([]int64, 501))
		if k, ok := kindOf(err); !ok || k != contracts.Permanent || !strings.Contains(err.Error(), "instrument names: 501 ids, at most 500") {
			t.Fatalf("err %v", err)
		}
		_, err = (&instrumentNameStore{db: noCallDB{t}}).InstrumentNames(ctx, []int64{0})
		if k, ok := kindOf(err); !ok || k != contracts.Permanent || !strings.Contains(err.Error(), "instrument id 0") {
			t.Fatalf("err %v", err)
		}
	})
}
