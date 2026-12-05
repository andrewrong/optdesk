package candidate

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// derivedDB serves every stored row of the day and kind with the derived currency the read query puts after the
// columns of the view: the contract is "the query returns each row with its currency, explicit or from master".
type derivedDB struct {
	rows [][]any
}

func (f *derivedDB) InsertAll(context.Context, string, [][]any) (int, error) { return 0, nil }

func (f *derivedDB) Select(_ context.Context, _ string, args []any, scan func(scanner) error) error {
	for _, r := range f.rows {
		if !r[0].(time.Time).Equal(args[0].(time.Time)) || r[2].(string) != args[1].(string) {
			continue
		}
		if err := scan(argScanner(r)); err != nil {
			return err
		}
	}
	return nil
}

func (f *derivedDB) Close() error { return nil }

func (f *derivedDB) add(t *testing.T, runID string, instrument int, derived string) {
	t.Helper()
	c := sample(runID, time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC), new(1))
	c.InstrumentID = instrument
	a, err := rowArgs(c)
	if err != nil {
		t.Fatal(err)
	}
	f.rows = append(f.rows, append(a, derived))
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// covers: A2
func TestDerivedJpyRowNotReadAsUsd(t *testing.T) {
	t.Parallel()
	db := &derivedDB{}
	db.add(t, "jp", 50, "JPY")
	s := &Store{db: db}
	ctx := context.Background()
	if got, err := s.Candidates(ctx, "2026-11-06", "short_put"); err != nil || len(got) != 0 {
		t.Errorf("Candidates = %+v, %v; want none", got, err)
	}
	if got, err := s.CandidatesIn(ctx, "2026-11-06", "short_put", "USD"); err != nil || len(got) != 0 {
		t.Errorf("CandidatesIn USD = %+v, %v; want none", got, err)
	}
	got, err := s.CandidatesIn(ctx, "2026-11-06", "short_put", "JPY")
	if err != nil || len(got) != 1 || got[0].Currency != "JPY" {
		t.Errorf("CandidatesIn JPY = %+v, %v; want the row in JPY", got, err)
	}
}

// covers: A3
func TestUndeterminableCurrencyExcludedAndWarned(t *testing.T) {
	t.Parallel()
	db := &derivedDB{}
	db.add(t, "us", 42, "USD")
	db.add(t, "us", 43, "")
	db.add(t, "us", 44, "")
	buf := &syncBuf{}
	s := &Store{db: db, log: slog.New(slog.NewTextHandler(buf, nil))}
	got, err := s.Candidates(context.Background(), "2026-11-06", "short_put")
	if err != nil || len(got) != 1 || got[0].InstrumentID != 42 {
		t.Fatalf("Candidates = %+v, %v; want only instrument 42", got, err)
	}
	log := buf.String()
	for _, want := range []string{"level=WARN", "excluded=2", "kind=short_put", "day=2026-11-06"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}
