package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

const jpStockDay = contracts.Day("2026-12-17") // the Tokyo day of jpStockClock; New York is still on the 16th

// 2026-12-16 20:30 UTC: 15:30 in New York, 05:30 on the 17th in Tokyo.
var jpStockClock = fakeClock{time.Date(2026, 12, 16, 20, 30, 0, 0, time.UTC)}

// noUSD is a USD candidate reader with no row on any day.
type noUSD struct{}

func (noUSD) Candidates(context.Context, contracts.Day, string) ([]store.Candidate, error) {
	return []store.Candidate{}, nil
}

// jpCands holds JPY short put rows of 4063 for its day only.
type jpCands struct{ day contracts.Day }

func (j jpCands) CandidatesIn(_ context.Context, day contracts.Day, kind, cur string) ([]candidatecur.Row, error) {
	if day != j.day || kind != "short_put" || cur != "JPY" {
		return []candidatecur.Row{}, nil
	}
	one := 1
	y := "0.10"
	c := store.Candidate{
		SessionDay: day, RunID: "jp-run", Kind: kind, InstrumentID: 701, RuleVersion: "t", Issuer: "4063",
		UnderlyingID: 7, Expiry: "2027-02-10", DTE: 56, Right: "put", Strike: "5000", Multiplier: 100, BidEod: "80",
		BreakEven: "4920", AnnualizedYield: &y, Status: "ok", Gates: "[]", Marks: "[]", Fits: "{}",
		EarningsState: "listed", Rank: &one, ComputedAt: time.Date(2026, 12, 16, 22, 0, 0, 0, time.UTC),
	}
	return []candidatecur.Row{{Candidate: c, Currency: "JPY"}}, nil
}

// usCands holds one ok USD short put row of AAPL on any day.
type usCands struct{}

func (usCands) Candidates(_ context.Context, day contracts.Day, kind string) ([]store.Candidate, error) {
	one := 1
	return []store.Candidate{{
		SessionDay: day, RunID: "us-run", Kind: kind, InstrumentID: 101, RuleVersion: "t", Issuer: "AAPL",
		UnderlyingID: 1, Expiry: "2026-12-18", DTE: 30, Right: "put", Strike: "90", Multiplier: 100, BidEod: "1.2",
		BreakEven: "88.8", Status: "ok", Gates: "[]", Marks: "[]", Fits: "{}", EarningsState: "listed", Rank: &one,
		ComputedAt: time.Date(2026, 11, 10, 22, 0, 0, 0, time.UTC),
	}}, nil
}

type jpNames struct{}

func (jpNames) InstrumentNames(_ context.Context, ids []int64) ([]store.InstrumentName, error) {
	var out []store.InstrumentName
	for _, id := range ids {
		switch id {
		case 7:
			out = append(out, store.InstrumentName{InstrumentID: 7, Type: "stock", Name: "4063"})
		case 1:
			out = append(out, store.InstrumentName{InstrumentID: 1, Type: "stock", Name: "AAPL"})
		}
	}
	return out, nil
}

func jpReaders(day contracts.Day) siteReaders {
	return siteReaders{cands: noUSD{}, candCur: jpCands{day}, names: jpNames{}}
}

func TestStockPageJPCandidates(t *testing.T) {
	t.Parallel()
	// covers: A1
	a, _ := testApp(t, "")
	h := siteHandler(a, jpStockClock, "", jpReaders(jpStockDay), echoHandler, http.NotFoundHandler())
	body := candidatesGet(t, h, http.MethodGet, "/options/stock/4063").Body.String()
	if strings.Contains(body, "No candidate rows for this underlying") || !strings.Contains(body, "5000") {
		t.Fatalf("no JP rows on the stock page: %s", body)
	}
}

// tokyoOnlyCal has the Tokyo session of 2026-11-11 open and every other calendar closed.
type tokyoOnlyCal struct{ liveJPCal }

func (c tokyoOnlyCal) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	if id != "XTKS" {
		return clock.Session{CalendarID: id, Day: day}, nil
	}
	return c.liveJPCal.Session(ctx, id, day)
}

func TestStockRefreshJPSymbols(t *testing.T) {
	t.Parallel()
	// covers: A2
	at := time.Date(2026, 11, 11, 1, 0, 0, 0, time.UTC) // 10:00 in Tokyo, 20:00 the evening before in New York
	r := newLiveRig(t, true, nil, at)
	r.l.d.Calendar = tokyoOnlyCal{}
	a, _ := testApp(t, "")
	rd := jpReaders("2026-11-11")
	rd.live = r.l
	h := siteHandler(a, r.clk, "", rd, echoHandler, http.NotFoundHandler())
	body := candidatesGet(t, h, http.MethodGet, "/options/stock/4063").Body.String()
	if !strings.Contains(body, `"refresh":{"enabled":true,"symbols":["4063"]`) {
		t.Fatalf("JP refresh state: %s", body)
	}
	rd = siteReaders{cands: usCands{}, candCur: jpCands{"2026-11-11"}, names: jpNames{}, live: r.l}
	h = siteHandler(a, r.clk, "", rd, echoHandler, http.NotFoundHandler())
	body = candidatesGet(t, h, http.MethodGet, "/options/stock/AAPL").Body.String()
	if !strings.Contains(body, `"refresh":{"enabled":false`) || !strings.Contains(body, "market closed") {
		t.Fatalf("US page: %s", body)
	}
}

// jpPlan plans n contracts for each of the underlyings 7 (4063) and 8 (another Tokyo stock) in the slot 0905 only.
type jpPlan struct{ n int }

func (p jpPlan) Plan(_ context.Context, _ contracts.Day, slot string, _ ...int64) ([]contracts.OptionOpenItem, error) {
	if slot != "0905" {
		return nil, nil
	}
	return append(liveItems(7, p.n), liveItems(8, p.n)...), nil
}

type jpInsts struct{ liveInsts }

func (j jpInsts) Instruments(ctx context.Context, ids []int64) ([]store.Instrument, error) {
	out, err := j.liveInsts.Instruments(ctx, ids)
	for i := range out {
		switch out[i].ID {
		case 7:
			out[i].Spec.Name = "4063"
		case 8:
			out[i].Spec.Name = "6981"
		}
		out[i].Spec.Currency = "JPY"
	}
	return out, err
}

func TestLiveRefreshJPTargets(t *testing.T) {
	t.Parallel()
	// covers: A3
	at := time.Date(2026, 11, 11, 1, 0, 0, 0, time.UTC)
	for n, want := range map[int]int{25: 25, 60: liveMaxContracts} {
		r := newLiveRig(t, true, nil, at)
		r.l.d.Calendar = tokyoOnlyCal{}
		r.l.d.Plan = jpPlan{n: n}
		r.l.d.Insts = jpInsts{}
		// Only 4063 is asked: with 6981 the first case would total 50. The second case is held to the existing limit.
		if a := r.l.refresh(t.Context(), []string{"4063"}); a.Total != want || a.Fresh != want {
			t.Errorf("n %d: answer %+v, want %d", n, a, want)
		}
	}
}
