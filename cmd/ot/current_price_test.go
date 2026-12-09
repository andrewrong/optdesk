package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
)

type spotRowsFake map[int64]contracts.SpotPrice

func (f spotRowsFake) SpotPrice(_ context.Context, id int64) (contracts.SpotPrice, bool, error) {
	r, ok := f[id]
	return r, ok, nil
}

// sessionCal has one session on every day, 13:30 to 20:00 UTC.
type sessionCal struct{}

func (sessionCal) Session(_ context.Context, id string, d contracts.Day) (clock.Session, error) {
	t, _ := time.Parse(time.DateOnly, string(d))
	return clock.Session{CalendarID: id, Day: d, IsSession: true, OpenAt: t.Add(13*time.Hour + 30*time.Minute), CloseAt: t.Add(20 * time.Hour)}, nil
}

func (sessionCal) NextSession(ctx context.Context, id string, d contracts.Day) (clock.Session, error) {
	t, _ := time.Parse(time.DateOnly, string(d))
	return sessionCal{}.Session(ctx, id, contracts.Day(t.AddDate(0, 0, 1).Format(time.DateOnly)))
}

// covers: A1
func TestPagesShowSameCachedSpot(t *testing.T) {
	t.Parallel()
	got := time.Date(2026, 12, 8, 15, 0, 5, 0, time.UTC)
	rows := spotRowsFake{7: {InstrumentID: 7, Price: 101.25, Currency: "USD", ReceivedAt: got}}
	idOf := func(_ context.Context, s string) (int64, bool, error) { return 7, s == "AAPL", nil }
	r := newCurrentPrice(idOf, rows, sessionCal{}, func(context.Context, string) (string, error) { return "XNYS", nil },
		fakeClock{got.Add(time.Minute)})

	cand, ok, err := r.Current(context.Background(), "AAPL") // the candidates page, the structures page and the boards read this
	if err != nil || !ok {
		t.Fatalf("Current = %+v, %v, %v", cand, ok, err)
	}
	co, ok, err := companiesSpot(r)(context.Background(), "AAPL", "2026-12-08") // the companies page
	if err != nil || !ok {
		t.Fatalf("companies spot = %+v, %v, %v", co, ok, err)
	}
	if cand.Price != "101.25" || co.Price != cand.Price || !co.At.Equal(cand.At) || !cand.At.Equal(got) {
		t.Errorf("candidates %+v and companies %+v differ, want price 101.25 at %v", cand, co, got)
	}
	if cand.Stale || co.Stale {
		t.Errorf("a one minute old price in session is stale")
	}
}

// covers: A1
func TestSitePagesConfigsShareOnePriceReader(t *testing.T) {
	t.Parallel()
	got := time.Date(2026, 12, 8, 15, 0, 5, 0, time.UTC)
	rows := spotRowsFake{7: {InstrumentID: 7, Price: 101.25, Currency: "USD", ReceivedAt: got}}
	idOf := func(_ context.Context, s string) (int64, bool, error) { return 7, s == "AAPL", nil }
	r := newCurrentPrice(idOf, rows, sessionCal{}, func(context.Context, string) (string, error) { return "XNYS", nil },
		fakeClock{got.Add(time.Minute)})
	a := &app{}
	rd := siteReaders{}
	reads := map[string]func(context.Context, string) (shared.CurrentPrice, bool, error){
		"candidates": candidatesConfig(time.UTC, "r", "b", "s", candidateReaders{Price: &r}).CurrentPrice,
		"structures": structuresConfig(a, rd, []string{"main"}, "b", &r).CurrentPrice,
		"board":      stockConfig(a, rd, "AAPL", &r).CurrentPrice,
	}
	for name, read := range reads {
		if read == nil {
			t.Fatalf("%s page has no current price reader", name)
		}
		p, ok, err := read(context.Background(), "AAPL")
		if err != nil || !ok || p.Price != "101.25" || !p.At.Equal(got) || p.Stale {
			t.Errorf("%s: price = %+v, %v, %v; want 101.25 at %v", name, p, ok, err, got)
		}
	}
}
