package main

import (
	"context"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/ivhistory"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

const (
	ivwKey  = "market.iv_ibkr|underlying|AAPL"
	ivwData = "readings.reading"
	// ivwView is the name package presence reads the implied volatility under.
	ivwView = "readings.iv_ibkr"
)

// ivwStore is the readings store of iv_history.
type ivwStore struct {
	mu   sync.Mutex
	rows map[contracts.Day]contracts.ReadingRecord // of AAPL
}

func (s *ivwStore) InsertReadings(_ context.Context, rows []contracts.ReadingRecord) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rows {
		s.rows[contracts.Day(r.Day.Format(time.DateOnly))] = r
	}
	return len(rows), nil
}

func (s *ivwStore) UpsertReadings(ctx context.Context, rows []contracts.ReadingRecord) (readingkey.WriteCount, error) {
	_, err := s.InsertReadings(ctx, rows)
	return readingkey.WriteCount{}, err
}

func (s *ivwStore) LatestReadings(_ context.Context, _, _, _ string, from, to contracts.Day) ([]contracts.ReadingRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.ReadingRecord
	for _, d := range slices.Sorted(maps.Keys(s.rows)) {
		if d >= from && d <= to {
			out = append(out, s.rows[d])
		}
	}
	return out, nil
}

// okDays are the days with an ok reading.
func (s *ivwStore) okDays() []contracts.Day {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.Day
	for _, d := range slices.Sorted(maps.Keys(s.rows)) {
		if string(s.rows[d].State) == "ok" {
			out = append(out, d)
		}
	}
	return out
}

func (s *ivwStore) seed(days ...contracts.Day) {
	for _, d := range days {
		t, _ := time.Parse(time.DateOnly, string(d))
		text := "0.2"
		r := contracts.ReadingRecord{Name: "market.iv_ibkr", SubjectKind: "underlying", Subject: "AAPL",
			Day: types.SerializableDate{Time: t}, Value: &text, Rev: 1}
		r.State = "ok"
		s.rows[d] = r
	}
}

// ivJob is the iv_history job of AAPL over the readings, which become the view of the world.
func ivJob(t *testing.T, readings *ivwStore) func(*swWorld) []contracts.Job {
	return func(w *swWorld) []contracts.Job {
		w.store.more = func(dataset string, from, to completeness.ObservationDay) []completeness.Stored {
			var out []completeness.Stored
			for _, d := range readings.okDays() {
				if od := completeness.ObservationDay(d); dataset == ivwView && od >= from && od <= to {
					out = append(out, completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: ivwKey, Day: od},
						Status: completeness.StatusOK, Value: "0.2"})
				}
			}
			return out
		}
		entries := []jobs.WatchEntry{{Market: "US",
			Contract: broker.Contract{SecType: "STK", Symbol: "AAPL", Exchange: "SMART", Currency: "USD", ConID: fwConID}}}
		j, err := ivhistory.New(&fwSource{clk: w.clk}, readings, readings, entries,
			func(s string) (string, error) { return s, nil }, w.clk)
		if err != nil {
			t.Fatal(err)
		}
		return []contracts.Job{j}
	}
}

func TestFillPassIVHoleOneRequest(t *testing.T) {
	t.Parallel()
	// covers: A3
	readings := &ivwStore{rows: map[contracts.Day]contracts.ReadingRecord{}}
	readings.seed(fwDays("2026-09-01", "2026-09-04")...)
	readings.seed(fwDays("2026-10-19", fwDue)...)
	w := newSW(t, ivJob(t, readings))
	w.turn(t)

	if got, want := w.requests("iv_history"), []string{"iv_history 2026-10-16"}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
	if got, want := readings.okDays(), fwDays("2026-09-01", fwDue); !slices.Equal(got, want) {
		t.Fatalf("readings of %v, want %v", got, want)
	}
	wantDone(t, w, ivwData, ivwKey, "2026-10-16", workitem.StateDone)
}
