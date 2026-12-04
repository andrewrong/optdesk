package instrument

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

// rebindFake holds osi extraO on instrument 7, whose valid ibkr_conid is 555; keyID asks for 12345.
func rebindFake() *fakeDB {
	f := newFake()
	f.ids[extraO] = 7
	f.answer = func(sql string, args []any, scan func(scanner) error) (bool, error) {
		if sql == identifierSQL && args[0] == int64(7) && args[1] == "ibkr_conid" {
			return true, scan(valsScanner{"555"})
		}
		if sql == daySQL {
			return true, scan(valsScanner{"2026-12-04"})
		}
		return false, nil
	}
	return f
}

func rebindStore(f *fakeDB, buf *bytes.Buffer) *instrumentStore {
	h := slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	return &instrumentStore{db: f, log: slog.New(h)}
}

func TestResolveRebindsOsiToNewConid(t *testing.T) { // covers: A1
	t.Parallel()
	f := rebindFake()
	var buf bytes.Buffer
	id, err := rebindStore(f, &buf).ResolveInstrument(context.Background(), keyID, goodSpec(), []store.Identifier{extraO})
	if err != nil {
		t.Fatal(err)
	}
	if id != 7 || f.ids[keyID] != 7 {
		t.Fatalf("id %d, key bound to %d: want 7 both", id, f.ids[keyID])
	}
	for _, q := range f.stmts {
		if q == insertInstrumentSQL {
			t.Fatal("a new instrument was created")
		}
	}
	line := buf.String()
	for _, want := range []string{"level=INFO", "261120C00450000", "555", "12345", "2026-12-04"} {
		if !strings.Contains(line, want) {
			t.Fatalf("log %q lacks %q", line, want)
		}
	}
	if n := strings.Count(line, "\n"); n != 1 {
		t.Fatalf("%d log lines, want 1", n)
	}
}

func TestResolveRebindKeepsOldConidInHistory(t *testing.T) { // covers: A2
	t.Parallel()
	f := rebindFake()
	var buf bytes.Buffer
	if _, err := rebindStore(f, &buf).ResolveInstrument(context.Background(), keyID, goodSpec(), []store.Identifier{extraO}); err != nil {
		t.Fatal(err)
	}
	closeAt, insertAt := -1, -1
	for i, q := range f.stmts {
		switch {
		case q == closeConIDSQL && f.args[i][0] == int64(7):
			closeAt = i
		case q == insertIdentifierSQL && f.args[i][1] == "ibkr_conid" && f.args[i][2] == "12345":
			insertAt = i
		case strings.HasPrefix(strings.TrimSpace(q), "DELETE"):
			t.Fatalf("a delete ran: %s", q)
		}
	}
	if closeAt < 0 || insertAt < 0 || closeAt > insertAt {
		t.Fatalf("close at %d, insert at %d: want the old id closed (valid_to) before the new one is inserted", closeAt, insertAt)
	}
}

func TestResolveNonOsiConflictStillRefused(t *testing.T) { // covers: A3
	t.Parallel()
	isin := store.Identifier{Scheme: "isin", Value: "US0000000001"}
	other := store.Identifier{Scheme: "osi", Value: "SPY   261120P00450000"}
	cases := []struct {
		name  string
		seed  map[store.Identifier]int64
		extra []store.Identifier
	}{
		{"non-osi held with a conid", map[store.Identifier]int64{isin: 7}, []store.Identifier{isin}},
		{"two osi on two instruments", map[store.Identifier]int64{extraO: 7, other: 8}, []store.Identifier{extraO, other}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := rebindFake()
			maps.Copy(f.ids, c.seed)
			f.answer = func(sql string, args []any, scan func(scanner) error) (bool, error) {
				if sql == identifierSQL {
					return true, scan(valsScanner{"555"})
				}
				return false, nil
			}
			var buf bytes.Buffer
			_, err := rebindStore(f, &buf).ResolveInstrument(context.Background(), keyID, goodSpec(), c.extra)
			assertPermanent(t, err)
			assertNoWrite(t, f, keyID)
			for _, q := range f.stmts {
				if q == closeConIDSQL {
					t.Fatal("an identifier was closed")
				}
			}
		})
	}
}
