package option_boards

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

// nameFake answers the names it holds and records each call; an id it does not hold is absent.
type nameFake struct {
	mu    sync.Mutex
	names map[int64]string
	err   error
	calls [][]int64
}

func (f *nameFake) InstrumentNames(_ context.Context, ids []int64) ([]store.InstrumentName, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, slices.Clone(ids))
	if f.err != nil {
		return nil, f.err
	}
	var out []store.InstrumentName
	for _, id := range ids {
		if n, ok := f.names[id]; ok {
			out = append(out, store.InstrumentName{InstrumentID: id, Type: "stock", Name: n})
		}
	}
	return out, nil
}

// tickerNames names the underlyings of the fixtures: 1 and 7 are AAPL, 2 and 8 are MSFT.
func tickerNames() *nameFake {
	return &nameFake{names: map[int64]string{1: "AAPL", 2: "MSFT", 7: "AAPL", 8: "MSFT"}}
}

func TestNamesReaderError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	sc := stockCfg(stockDay, stockFixture(), "AAPL")
	sc.Names = &nameFake{err: boom}
	if _, err := BuildStock(context.Background(), sc, nil, stockDay, buildAt); !errors.Is(err, boom) {
		t.Errorf("stock page err = %v", err)
	}
}

func TestChainDayNoteShown(t *testing.T) {
	t.Parallel()
	p, _ := buildStockPayload(t, stockCfg(stockDay, stockFixture(), "AAPL"), stockDay)
	if p.Notice == nil || !strings.HasSuffix(*p.Notice, ". Volume from 2026-11-09 (chain day)") {
		t.Errorf("notice = %v", p.Notice)
	}
}

func TestStockKeyTicker(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"AAPL", "aapl"} {
		p, _ := buildStockPayload(t, stockCfg(stockDay, stockFixture(), key), stockDay)
		if p.Top.Symbol != "AAPL" || len(p.Matrix.Cells) != 3 {
			t.Errorf("key %q: symbol %q, cells %d", key, p.Top.Symbol, len(p.Matrix.Cells))
		}
		if p.Top.Name == nil || *p.Top.Name != "AAPL" {
			t.Errorf("key %q: top.name = %v", key, p.Top.Name)
		}
	}
}

func TestStockKeyIssuerStillMatches(t *testing.T) {
	t.Parallel()
	p, _ := buildStockPayload(t, stockCfg(stockDay, stockFixture(), issuerApple), stockDay)
	if len(p.Matrix.Cells) != 3 || p.Top.Symbol != "AAPL" {
		t.Errorf("symbol %q, cells %d", p.Top.Symbol, len(p.Matrix.Cells))
	}
	// no names reader: the issuer text is the key and the display name
	c := stockCfg(stockDay, stockFixture(), issuerApple)
	c.Names = nil
	p, _ = buildStockPayload(t, c, stockDay)
	if len(p.Matrix.Cells) != 3 || p.Top.Symbol != issuerApple || p.Top.Name != nil {
		t.Errorf("symbol %q, cells %d, name %v", p.Top.Symbol, len(p.Matrix.Cells), p.Top.Name)
	}
}

func TestStockBareKeyIsTicker(t *testing.T) {
	t.Parallel()
	f := tickerNames()
	c := stockCfg(stockDay, stockFixture(), "")
	c.Names = f
	p, _ := buildStockPayload(t, c, stockDay)
	if p.Top.Symbol != "AAPL" || len(p.Matrix.Cells) != 3 {
		t.Errorf("symbol %q, cells %d", p.Top.Symbol, len(p.Matrix.Cells))
	}
	if len(f.calls) != 1 {
		t.Errorf("names read %d times, want once", len(f.calls))
	}
}
