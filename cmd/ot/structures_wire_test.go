package main

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

type wireEarnings struct{ store.EarningsDateReader }

func (wireEarnings) EarningsDates(context.Context, string, contracts.Day, contracts.Day) ([]contracts.EarningsDate, error) {
	return nil, nil
}

type wireUnderlying struct{ underlying.Reader }

func TestStructuresWireEarnings(t *testing.T) {
	t.Parallel()
	// covers: A6
	earn, under := wireEarnings{}, wireUnderlying{}
	cfg := structuresConfig(&app{}, siteReaders{earnings: earn, underlying: under}, []string{"main"}, "b", nil)
	if cfg.Earnings != store.EarningsDateReader(earn) || cfg.Underlying != underlying.Reader(under) {
		t.Fatalf("structures config readers = %v, %v; want the site earnings and underlying readers", cfg.Earnings, cfg.Underlying)
	}
	bare := structuresConfig(&app{}, siteReaders{}, []string{"main"}, "b", nil)
	if bare.Earnings != nil || bare.Underlying != nil {
		t.Fatalf("site without readers gave %v, %v; want nil", bare.Earnings, bare.Underlying)
	}
}

type wireCandidates struct{ store.CandidateReader }

func TestStructuresWireCandidates(t *testing.T) {
	t.Parallel()
	// covers: A4
	cands := wireCandidates{}
	cfg := structuresConfig(&app{}, siteReaders{cands: cands}, []string{"main"}, "b", nil)
	if cfg.Candidates != store.CandidateReader(cands) {
		t.Fatalf("structures config candidates = %v; want the site candidate reader", cfg.Candidates)
	}
	if bare := structuresConfig(&app{}, siteReaders{}, []string{"main"}, "b", nil); bare.Candidates != nil {
		t.Fatalf("site without a candidate reader gave %v; want nil", bare.Candidates)
	}
}
