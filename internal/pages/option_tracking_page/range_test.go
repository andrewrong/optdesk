package option_tracking_page

import (
	"bytes"
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optiontrack"
	"github.com/andrewrong/optdesk/internal/compute/trackapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// fakeRange answers the range read from the per-day rows of a rig and records what it was asked for.
type fakeRange struct {
	names map[int64]string
	byKey map[string][]store.Candidate // "day|kind"
	named *[][]string
	read  *[][]int
}

func (f fakeRange) UnderlyingIDs(_ context.Context, names []string) ([]store.InstrumentName, error) {
	*f.named = append(*f.named, names)
	var out []store.InstrumentName
	for id, n := range f.names {
		if slices.Contains(names, n) {
			out = append(out, store.InstrumentName{InstrumentID: id, Name: n})
		}
	}
	slices.SortFunc(out, func(a, b store.InstrumentName) int { return int(a.InstrumentID - b.InstrumentID) })
	return out, nil
}

func (f fakeRange) CandidatesRange(_ context.Context, from, to contracts.Day, kinds []string,
	underlyings []int) ([]store.Candidate, error) {
	*f.read = append(*f.read, underlyings)
	var days []contracts.Day
	for key := range f.byKey {
		if day := contracts.Day(key[:10]); day >= from && day <= to && !slices.Contains(days, day) {
			days = append(days, day)
		}
	}
	slices.Sort(days)
	slices.Reverse(days)
	var out []store.Candidate
	for _, day := range days {
		for _, kind := range kinds {
			for _, c := range f.byKey[string(day)+"|"+kind] {
				if slices.Contains(underlyings, c.UnderlyingID) {
					out = append(out, c)
				}
			}
		}
	}
	return out, nil
}

// ranged is the config of r with a range reader over its candidate rows.
func ranged(r *rig) (Config, *[][]string, *[][]int) {
	c := r.config()
	named, read := new([][]string), new([][]int)
	c.Range = fakeRange{names: r.names, byKey: r.candidates, named: named, read: read}
	return c, named, read
}

// covers: A3
func TestTrackingNoPositionsNoCandidateRead(t *testing.T) {
	t.Parallel()
	for _, withRange := range []bool{true, false} {
		r := newRig()
		r.replay.out = compute.LedgerResult{Positions: []compute.LedgerPosition{
			{PositionID: "p1", Underlying: "AAPL", Status: "closed", Right: "P", Expiry: "2026-10-16", Strike: "150"}}}
		r.candidates["2026-11-10|short_put"] = []store.Candidate{cand("short_put", "2026-11-10", "AAPL", "")}
		c, named, read := ranged(r)
		if !withRange {
			c.Range = nil
		}
		in, _, gs, err := gather(context.Background(), c, "main", buildDay)
		if err != nil || len(gs) != 0 || len(in.Events) != 0 {
			t.Fatalf("range %v: err = %v gaps = %v events = %v", withRange, err, gs, in.Events)
		}
		if len(r.candAsked) != 0 || len(*named) != 0 || len(*read) != 0 {
			t.Fatalf("range %v: per-day reads = %v, name reads = %v, range reads = %v", withRange, r.candAsked, *named, *read)
		}
	}
}

// heldRig holds an open put and an open call of AAPL, a name that two instruments carry (1 and 3), and candidate
// rows of those and of MSFT (2), which nobody holds, over the days of the lookback and one day before it.
func heldRig() *rig {
	r := newRig()
	r.replay.out = compute.LedgerResult{Positions: []compute.LedgerPosition{
		{PositionID: "p1", Underlying: "AAPL", Status: "open", Right: "P", Expiry: "2026-12-18", Strike: "150", Quantity: "-1"},
		{PositionID: "p2", Underlying: "AAPL", Status: "open", Right: "C", Expiry: "2026-12-18", Strike: "150", Quantity: "-1"},
	}}
	r.names = map[int64]string{1: "AAPL", 2: "MSFT", 3: "AAPL"}
	r.catalogIDs = []int64{1, 2, 3}
	row := func(kind, day, alias string, underlying int, earnings contracts.Day) {
		c := cand(kind, day, "x", alias)
		c.UnderlyingID, c.NextEarnings, c.Right = underlying, &earnings, "call"
		r.candidates[day+"|"+kind] = append(r.candidates[day+"|"+kind], c)
	}
	row("short_put", "2026-11-09", "", 2, "2026-11-11")
	row("short_put", "2026-11-09", "", 1, "2026-11-20")
	row("covered_call", "2026-11-09", "main", 3, "2026-11-21")
	row("held_call_guard", "2026-11-09", "other", 1, "2026-11-22")
	row("held_call_guard", "2026-11-06", "main", 3, "2026-11-23")
	row("short_put", "2026-11-03", "", 3, "2026-11-24")
	row("short_put", "2026-11-02", "", 1, "2026-11-25")
	return r
}

// covers: A1
func TestTrackingReadsOnlyNeededUnderlyings(t *testing.T) {
	t.Parallel()
	r := heldRig()
	c, named, read := ranged(r)
	in, _, _, err := gather(context.Background(), c, "main", buildDay)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.candAsked) != 0 {
		t.Fatalf("per-day reads = %v", r.candAsked)
	}
	if want := [][]string{{"AAPL"}}; !reflect.DeepEqual(*named, want) {
		t.Fatalf("name reads = %v", *named)
	}
	if want := [][]int{{1, 3}}; !reflect.DeepEqual(*read, want) {
		t.Fatalf("range reads = %v", *read)
	}
	var got []contracts.Day
	for _, e := range in.Events {
		if e.Underlying != "AAPL" {
			t.Fatalf("event of %q", e.Underlying)
		}
		got = append(got, e.NextEarnings)
	}
	// Newest day first; the guard row of another account and the row before the lookback are left out.
	if want := []contracts.Day{"2026-11-20", "2026-11-21", "2026-11-23", "2026-11-24"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("events = %v", got)
	}
}

// covers: A2
func TestTrackingPageSameAsPerDayRead(t *testing.T) {
	t.Parallel()
	build := func(withRange, withRows bool) ([]byte, *rig) {
		r := heldRig()
		if !withRows {
			clear(r.candidates)
		}
		c, _, _ := ranged(r)
		if !withRange {
			c.Range = nil
		}
		c.RunID, c.BuildID, c.Scope, c.Zone = "r1", "b1", "s1", time.UTC
		c.Ledger = aliasLedger{rows: []store.FlexTradeRow{{TransactionID: "t1", Revision: 1, Attributes: `{}`}}, aliases: []string{"main"}}
		c.Tracker = optiontrack.New()
		c.Params = trackapi.TrackParams{MarkMaxAgeSessions: 3, RecentDays: 30}
		return buildRaw(t, c), r
	}
	old, _ := build(false, true)
	got, r := build(true, true)
	if len(r.candAsked) != 0 {
		t.Fatalf("per-day reads = %v", r.candAsked)
	}
	if none, _ := build(false, false); bytes.Equal(old, none) {
		t.Fatalf("the events do not reach the page, so the comparison proves nothing: %s", old)
	}
	if !bytes.Equal(got, old) {
		t.Fatalf("pages differ:\n%s\n%s", old, got)
	}
}
