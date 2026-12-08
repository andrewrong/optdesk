package optionopen

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/contracts/gen"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

const pullDay = contracts.Day("2026-11-11")

// pullStores is one fake of the four ports the job reads and writes.
type pullStores struct {
	items    []contracts.OptionOpenItem
	refs     map[int64][]openquote.OptionRef
	insts    []store.Instrument
	written  [][]contracts.OptionOpen
	stored   map[string]contracts.OptionOpen // the upsert of the table: one row per day, slot and instrument
	writeErr error
	readErr  error
	planErr  error
	planDay  contracts.Day // the day of the last Plan read
	onlyDay  contracts.Day // when set, only this day has a stored plan
}

func (s *pullStores) Plan(_ context.Context, day contracts.Day, slot string, _ ...int64) ([]contracts.OptionOpenItem, error) {
	s.planDay = day
	if s.onlyDay != "" && day != s.onlyDay {
		return nil, nil
	}
	if slot != "0945" {
		return nil, nil
	}
	return s.items, s.planErr
}

func (s *pullStores) ListOptions(_ context.Context, u int64) ([]openquote.OptionRef, error) {
	return s.refs[u], nil
}

func (s *pullStores) PutOption(context.Context, openquote.OptionRef) error { return nil }

func (s *pullStores) InsertOptionOpen(_ context.Context, rows []contracts.OptionOpen) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	s.written = append(s.written, rows)
	if s.stored == nil {
		s.stored = map[string]contracts.OptionOpen{}
	}
	for _, r := range rows {
		s.stored[r.SessionDay.Format(time.DateOnly)+"|"+r.Slot+"|"+strconv.Itoa(r.InstrumentID)] = r
	}
	return nil
}

// total is the number of rows written, over all the calls.
func (s *pullStores) total() int {
	n := 0
	for _, w := range s.written {
		n += len(w)
	}
	return n
}

// OptionOpenSlot answers from the rows written.
func (s *pullStores) OptionOpenSlot(_ context.Context, day contracts.Day, slot string, ids []int64) ([]contracts.OptionOpen, error) {
	if s.readErr != nil {
		return nil, s.readErr
	}
	var out []contracts.OptionOpen
	for _, id := range ids {
		if r, ok := s.stored[string(day)+"|"+slot+"|"+strconv.FormatInt(id, 10)]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *pullStores) Instruments(_ context.Context, ids []int64) ([]store.Instrument, error) {
	var out []store.Instrument
	for _, in := range s.insts {
		for _, id := range ids {
			if in.ID == id {
				out = append(out, in)
			}
		}
	}
	return out, nil
}

func conidOf(id int64) store.Identifier {
	return store.Identifier{Scheme: "ibkr_conid", Value: strconv.FormatInt(id*10, 10)}
}

// seed makes stocks 1..n, each with perStock held puts from 95 down, and returns the stores. The stock u is "S<u>", its
// instrument id is u, and its option k has the instrument id u*1000+k.
func seed(stocks, perStock int) *pullStores {
	s := &pullStores{refs: map[int64][]openquote.OptionRef{}}
	for u := 1; u <= stocks; u++ {
		s.insts = append(s.insts, store.Instrument{ID: int64(u), Spec: store.InstrumentSpec{Type: "stock", Name: "S" + strconv.Itoa(u), Currency: "USD"},
			Identifiers: []store.Identifier{conidOf(int64(u))}})
		for k := range perStock {
			id := int64(u*1000 + k)
			strike := strconv.Itoa(95 - k)
			right := "P"
			s.insts = append(s.insts, store.Instrument{ID: id, Identifiers: []store.Identifier{conidOf(id)}})
			s.refs[int64(u)] = append(s.refs[int64(u)], openquote.OptionRef{UnderlyingID: int64(u), Currency: "USD", Exchange: "SMART",
				TradingClass: "S" + strconv.Itoa(u), Multiplier: "100", Expiry: "2026-12-11", Strike: strike, Right: right, InstrumentID: id})
			class := gen.OptionOpenItemClassHeld // a held contract is always inside the band
			s.items = append(s.items, contracts.OptionOpenItem{SessionDay: types.SerializableDate{Time: sessDay}, Slot: "0945",
				PlanID: "6ba7b811-9dad-11d1-80b4-00c04fd430c8", InstrumentID: int(id), UnderlyingID: u, Class: class, Rank: k + 1,
				PlannedSpot: 100, Sigma: 0.3, SigmaSource: gen.OptionOpenItemSigmaSourcePriorClose})
		}
	}
	return s
}

func newPull(t *testing.T, s *pullStores, b *fakeBroker) contracts.Job {
	t.Helper()
	j, err := NewPull(PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func runAll(t *testing.T, j contracts.Job) contracts.JobResult {
	t.Helper()
	keys, _, err := j.Plan(context.Background(), pullDay)
	if err != nil {
		t.Fatal(err)
	}
	return j.Run(context.Background(), pullDay, keys)
}

func TestNewPullNeedsItsPorts(t *testing.T) {
	t.Parallel()
	if _, err := NewPull(PullDeps{}); err == nil {
		t.Error("a job with no ports was built")
	}
}

func TestPullScheduleIsTheOpenPlusFiveMinutes(t *testing.T) {
	t.Parallel()
	s := seed(1, 1)
	j := newPull(t, s, newFake(100))
	sc, ok := j.(interface {
		Schedule() (string, string, string, time.Duration)
		RunBound() time.Duration
	})
	if !ok {
		t.Fatal("the job has no schedule")
	}
	cal, anchor, _, off := sc.Schedule()
	if j.ID() != "option_open" || cal != "XNYS" || anchor != "session_open" || off != 5*time.Minute || sc.RunBound() != 25*time.Minute {
		t.Errorf("id %s slot %s %s %v bound %v", j.ID(), cal, anchor, off, sc.RunBound())
	}
}

func TestPlanCutsKeysAtMostOneHundredTwentyContracts(t *testing.T) {
	t.Parallel()
	s := seed(5, 50) // 250 items: two stocks (100) per key, the fifth alone
	j := newPull(t, s, newFake(100))
	keys, hash, err := j.Plan(context.Background(), pullDay)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 3 || hash == "" || keys[0].DatasetID != PullDatasetID || keys[0].SubjectKey == keys[1].SubjectKey {
		t.Errorf("keys %v hash %q", keys, hash)
	}
	_, hash2, _ := newPull(t, seed(5, 50), newFake(100)).Plan(context.Background(), pullDay)
	if hash != hash2 {
		t.Error("the plan hash of the same plan differs")
	}
	_, hash3, _ := newPull(t, seed(5, 40), newFake(100)).Plan(context.Background(), pullDay)
	if hash == hash3 {
		t.Error("the plan hash does not follow the plan")
	}
}

func TestVanishedPlanRunIsRetryableWithFault(t *testing.T) {
	t.Parallel()
	s := &pullStores{}
	var buf bytes.Buffer
	b := newFake(100)
	j, err := NewPull(PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk,
		Log: slog.New(slog.NewTextHandler(&buf, nil))})
	if err != nil {
		t.Fatal(err)
	}
	if keys, hash, err := j.Plan(context.Background(), pullDay); err != nil || len(keys) != 0 || hash != "" {
		t.Fatalf("empty plan: keys %v hash %q err %v", keys, hash, err)
	}
	s.items = seed(2, 3).items
	if keys, _, err := j.Plan(context.Background(), pullDay); err != nil || len(keys) == 0 {
		t.Fatalf("stored plan: keys %v err %v", keys, err)
	}
	s.items = nil
	res := j.Run(context.Background(), pullDay, []contracts.ExpectedKey{{DatasetID: PullDatasetID, SubjectKey: "batch-001"}})
	if res.Err == nil || res.Err.Kind() != contracts.Retryable {
		t.Fatalf("Run: %v", res.Err)
	}
	if !strings.Contains(buf.String(), "fault stage=option_open day=2026-11-11 key=batch-001 reason=") {
		t.Errorf("log %q", buf.String())
	}
}

func TestRunWritesOneRowPerPlannedItemWithTheContractOfTheStores(t *testing.T) {
	t.Parallel()
	s := seed(2, 8)
	b := newFake(100)
	res := runAll(t, newPull(t, s, b))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if s.total() != 16 || res.Returned != 16 || res.Usable != 16 {
		t.Fatalf("written %d rows, returned %d usable %d", s.total(), res.Returned, res.Usable)
	}
	seen := map[int]bool{}
	for _, r := range s.stored {
		if seen[r.InstrumentID] || r.Slot != "0945" || r.Currency != "USD" || r.Status != stOK {
			t.Errorf("row %d slot %s status %d", r.InstrumentID, r.Slot, r.Status)
		}
		seen[r.InstrumentID] = true
	}
	c := b.optCalls[0][0]
	if c.SecType != "OPT" || c.Symbol != "S1" || c.Expiry != "20261211" || c.Right != "P" || c.Multiplier != "100" ||
		c.TradingClass != "S1" || c.ConID != 10000 || c.Exchange != "SMART" {
		t.Errorf("option contract %+v", c)
	}
}

func TestItemWithoutAStoredContractEndsError(t *testing.T) {
	t.Parallel()
	s := seed(1, 8)
	s.refs[1] = s.refs[1][1:] // the first item has no master.option_contract row
	res := runAll(t, newPull(t, s, newFake(100)))
	rows := s.stored
	if len(rows) != 8 {
		t.Fatalf("rows %d, want one per planned item", len(rows))
	}
	var bad []contracts.OptionOpen
	for _, r := range rows {
		if r.Status == stError {
			bad = append(bad, r)
		}
	}
	if len(bad) != 1 || bad[0].InstrumentID != 1000 || code(bad[0]) != "NO_CONTRACT" {
		t.Errorf("error rows %+v", bad)
	}
	if res.Err != nil {
		t.Errorf("7 of 8 ok is above the share: %v", res.Err)
	}
}

func TestPostconditionOkShareOfTheItemsNotDeferred(t *testing.T) {
	t.Parallel()
	s := seed(1, 10)
	b := newFake(100)
	b.opt = func(_ int, cs []broker.Contract) ([]broker.Quote, error) {
		qs := okQuotes(b.clk, cs)
		for i := range 6 { // 4 ok of 10: under 0.5
			qs[i] = broker.Quote{Contract: cs[i], Status: broker.StatusNoData, ReceivedAt: b.clk.Now()}
		}
		return qs, nil
	}
	res := runAll(t, newPull(t, s, b))
	if res.Err == nil || res.Err.Kind() != contracts.Permanent || res.Usable != 4 || res.Returned != 10 {
		t.Errorf("err %v usable %d returned %d, want a failed run with the 10 rows written", res.Err, res.Usable, res.Returned)
	}
	if s.total() != 10 {
		t.Error("the rows of a run that misses the share are still written")
	}

	// Half of the items deferred by the plan: 5 of the 5 that count are ok.
	s2 := seed(1, 10)
	for i := 5; i < 10; i++ {
		s2.items[i].Deferred = true
	}
	if res := runAll(t, newPull(t, s2, newFake(100))); res.Err != nil {
		t.Errorf("deferred items do not count against the share: %v", res.Err)
	}
}

func TestPullPastStopAfterRuns(t *testing.T) {
	t.Parallel()
	s := seed(1, 3)
	b := newFake(100)
	b.clk.Advance(15 * time.Minute) // 15:00Z is 10:00 ET
	var buf bytes.Buffer
	j, err := NewPull(PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk, Log: slog.New(slog.NewTextHandler(&buf, nil))})
	if err != nil {
		t.Fatal(err)
	}
	res := runAll(t, j)
	if res.Err != nil || s.total() != 3 || len(b.optCalls) == 0 {
		t.Errorf("err %v written %d calls %d; keys started after 10:00 ET run", res.Err, s.total(), len(b.optCalls))
	}
	if n := strings.Count(buf.String(), "started after stop_after"); n == 0 {
		t.Errorf("no health line: %q", buf.String())
	}
}

func TestPullRunsTheClockDate(t *testing.T) {
	t.Parallel()
	s := seed(1, 3)
	j := newPull(t, s, newFake(100))
	keys, _, _ := j.Plan(context.Background(), pullDay)
	res := j.Run(context.Background(), pullDay, keys)
	if res.Err != nil || s.total() != 3 {
		t.Fatalf("clock date: err %v written %d", res.Err, s.total())
	}
	s.stored = nil // a store with nothing final: the key is asked again
	s.writeErr = errors.New("db down")
	if res := j.Run(context.Background(), pullDay, keys); res.Err == nil || res.Err.Kind() != contracts.Retryable {
		t.Errorf("write failure: %v", res.Err)
	}
	if res := j.Run(context.Background(), pullDay, []contracts.ExpectedKey{{SubjectKey: "nope"}}); res.Err == nil || res.Err.Kind() != contracts.Permanent {
		t.Errorf("unknown key: %v", res.Err)
	}
}

func TestRunWithOnlyNonLiveQuotesFails(t *testing.T) {
	t.Parallel()
	s := seed(1, 10)
	b := newFake(100)
	b.opt = func(_ int, cs []broker.Contract) ([]broker.Quote, error) {
		qs := okQuotes(b.clk, cs)
		for i := range qs {
			qs[i].MarketDataType = 2
		}
		return qs, nil
	}
	res := runAll(t, newPull(t, s, b))
	if res.Err == nil || res.Err.Kind() != contracts.Permanent || res.Usable != 0 {
		t.Errorf("err %v usable %d, want a Permanent failure with no usable row", res.Err, res.Usable)
	}
}

func TestPlanReturnsTheRetryableErrorOfTheStore(t *testing.T) {
	t.Parallel()
	s := seed(1, 1)
	s.planErr = errors.New("db down")
	_, _, err := newPull(t, s, newFake(100)).Plan(context.Background(), pullDay)
	var typed contracts.TypedError
	if !errors.As(err, &typed) || typed.Kind() != contracts.Retryable {
		t.Fatalf("Plan err %v", err)
	}
}

func TestPullKeysCarryTheUSDataset(t *testing.T) {
	t.Parallel()
	keys, _, err := newPull(t, seed(5, 50), newFake(100)).Plan(context.Background(), pullDay)
	if err != nil || len(keys) == 0 {
		t.Fatalf("keys %v err %v", keys, err)
	}
	for _, k := range keys {
		if k.DatasetID != PullDatasetID {
			t.Errorf("key %+v", k)
		}
	}
}

func TestPullWindowIsXNYS(t *testing.T) {
	t.Parallel()
	j := newPull(t, seed(1, 1), newFake(100))
	cal, open, closeOff := j.(runner.Windowed).Window()
	if cal != "XNYS" || open != 0 || closeOff != 0 {
		t.Errorf("window %s %v %v", cal, open, closeOff)
	}
}

func TestRunReadsThePlanOfTheClockDate(t *testing.T) {
	t.Parallel()
	s := seed(1, 3)
	s.onlyDay = pullDay
	j := newPull(t, s, newFake(100)) // the clock is on 2026-11-11
	keys, _, err := j.Plan(context.Background(), pullDay)
	if err != nil || len(keys) == 0 {
		t.Fatalf("Plan: keys %v err %v", keys, err)
	}
	if res := j.Run(context.Background(), pullDay, keys); res.Err != nil || s.total() != 3 {
		t.Fatalf("Run: err %v written %d", res.Err, s.total())
	}
	if s.planDay != pullDay {
		t.Errorf("last plan read for %s, want %s", s.planDay, pullDay)
	}
}

func TestPullOfAPastDayIsRefused(t *testing.T) {
	t.Parallel()
	s := seed(1, 3)
	b := newFake(100)
	j := newPull(t, s, b) // the clock is on 2026-11-11
	keys, _, err := j.Plan(context.Background(), pullDay)
	if err != nil || len(keys) == 0 {
		t.Fatalf("Plan: keys %v err %v", keys, err)
	}
	res := j.Run(context.Background(), "2026-11-10", keys)
	if res.Err == nil || res.Err.Kind() != contracts.Permanent ||
		!strings.Contains(res.Err.Error(), "2026-11-10") || !strings.Contains(res.Err.Error(), "2026-11-11") {
		t.Fatalf("err %v", res.Err)
	}
	if len(b.optCalls) != 0 || s.total() != 0 {
		t.Errorf("quote calls %d, rows written %d; want none", len(b.optCalls), s.total())
	}
}

func TestRunWithNoPlanIsRetryable(t *testing.T) {
	t.Parallel()
	s := seed(1, 3)
	s.onlyDay = "2026-11-09"
	j := newPull(t, s, newFake(100))
	res := j.Run(context.Background(), pullDay, []contracts.ExpectedKey{{DatasetID: PullDatasetID, SubjectKey: "batch-001"}})
	if res.Err == nil || res.Err.Kind() != contracts.Retryable || !strings.Contains(res.Err.Error(), "the plan of 2026-11-11 is gone") {
		t.Fatalf("err %v", res.Err)
	}
}

func TestPullAfterIsThePlan(t *testing.T) {
	t.Parallel()
	d, ok := newPull(t, seed(1, 1), newFake(100)).(runner.Dependent)
	if !ok {
		t.Fatal("option_open is not a runner.Dependent")
	}
	if got := d.After(); len(got) != 1 || got[0] != "option_open_plan" {
		t.Fatalf("After() = %v", got)
	}
}

// unreadSpot is a fake broker whose underlying snapshot fails the first `bad` times (answer without a price, or the call error).
func unreadSpot(b *fakeBroker, bad int, callErr error) {
	b.under = func(n int) ([]broker.Quote, error) {
		if n < bad {
			if callErr != nil {
				return nil, callErr
			}
			return []broker.Quote{{Status: broker.StatusNoData}}, nil
		}
		return []broker.Quote{{Last: new(float64(100)), ReceivedAt: b.clk.Now()}}, nil
	}
}

func TestRunWithUnreadSpotIsRetryable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		callErr error
	}{
		{"call error", typedErr{contracts.Retryable}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := seed(1, 8)
			var buf bytes.Buffer
			b := newFake(100)
			unreadSpot(b, 1, tc.callErr)
			j, err := NewPull(PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk,
				Log: slog.New(slog.NewTextHandler(&buf, nil))})
			if err != nil {
				t.Fatal(err)
			}
			res := runAll(t, j)
			if res.Err == nil || res.Err.Kind() != contracts.Retryable {
				t.Fatalf("err %v, want Retryable", res.Err)
			}
			if !strings.Contains(res.Err.Error(), "planned items ok, under the share") || !strings.Contains(res.Err.Error(), "8") {
				t.Errorf("message %q", res.Err.Error())
			}
			if s.total() != 8 || len(s.stored) != 8 {
				t.Fatalf("written %d rows, want the 8 rows once", s.total())
			}
			if !strings.Contains(buf.String(), "fault stage=option_open day=2026-11-11 key=batch-001 reason=") {
				t.Errorf("log %q", buf.String())
			}
		})
	}
}

func TestRunWithNoSpotPriceIsPulledNotRetryable(t *testing.T) {
	t.Parallel()
	s := seed(1, 8)
	b := newFake(100)
	unreadSpot(b, 2, nil) // the first snapshot and the retry at the group end
	res := runAll(t, newPull(t, s, b))
	if res.Err != nil || res.Usable != 8 || res.Returned != 8 {
		t.Fatalf("err %v usable %d returned %d, want 8 usable rows and no error", res.Err, res.Usable, res.Returned)
	}
	if len(s.stored) != 8 {
		t.Fatalf("stored %d rows, want 8", len(s.stored))
	}
	for _, r := range s.stored {
		if r.Status != stOK || r.UnderlyingPrice != nil || r.UnderlyingEventTs != nil {
			t.Errorf("row %d status %d price %v, want status ok and no underlying price", r.InstrumentID, r.Status, r.UnderlyingPrice)
		}
	}
}

func TestRunRetryOfAKeyWhoseSpotCameBack(t *testing.T) {
	t.Parallel()
	s := seed(1, 8)
	b := newFake(100)
	unreadSpot(b, 1, typedErr{contracts.Retryable})
	j := newPull(t, s, b)
	if res := runAll(t, j); res.Err == nil || res.Err.Kind() != contracts.Retryable {
		t.Fatalf("first run: %v", res.Err)
	}
	res := runAll(t, j)
	if res.Err != nil || res.Usable != 8 || res.Returned != 8 {
		t.Fatalf("second run: err %v usable %d returned %d", res.Err, res.Usable, res.Returned)
	}
	for _, r := range s.stored {
		if r.Status != stOK {
			t.Errorf("row %d status %d", r.InstrumentID, r.Status)
		}
	}
}

func TestPartialRowsUnderShareAreRetryable(t *testing.T) {
	t.Parallel()
	s := seed(1, 10)
	b := newFake(100)
	b.opt = func(_ int, cs []broker.Contract) ([]broker.Quote, error) {
		qs := okQuotes(b.clk, cs)
		for i := range 6 { // a bid and no ask or IV: partial
			bid := qs[i].Bid
			qs[i] = broker.Quote{Contract: cs[i], Status: broker.StatusOK, Bid: bid, ReceivedAt: b.clk.Now()}
		}
		return qs, nil
	}
	res := runAll(t, newPull(t, s, b))
	if res.Err == nil || res.Err.Kind() != contracts.Retryable || res.Usable != 4 || res.Returned != 10 {
		t.Errorf("err %v usable %d returned %d, want Retryable with the 10 rows written", res.Err, res.Usable, res.Returned)
	}
	if s.total() != 10 {
		t.Errorf("written %d rows, want 10", s.total())
	}
}

func TestPullPartialUnchangedPermanent(t *testing.T) {
	t.Parallel()
	s := seed(1, 10)
	b := newFake(100)
	b.opt = func(_ int, cs []broker.Contract) ([]broker.Quote, error) {
		qs := okQuotes(b.clk, cs)
		for i := range 6 {
			bid := qs[i].Bid
			qs[i] = broker.Quote{Contract: cs[i], Status: broker.StatusOK, Bid: bid, ReceivedAt: b.clk.Now()}
		}
		return qs, nil
	}
	j := newPull(t, s, b)
	if res := runAll(t, j); res.Err == nil || res.Err.Kind() != contracts.Retryable {
		t.Fatalf("first run: %v, want Retryable", res.Err)
	}
	before := map[string]contracts.OptionOpen{}
	maps.Copy(before, s.stored)
	res := runAll(t, j)
	if res.Err == nil || res.Err.Kind() != contracts.Permanent {
		t.Fatalf("second run: %v, want Permanent", res.Err)
	}
	msg := res.Err.Error()
	if strings.Contains(msg, "slow broker") || !strings.Contains(msg, "partial=6") || !strings.Contains(msg, "did not change") {
		t.Errorf("error text %q", msg)
	}
	if len(s.stored) != len(before) {
		t.Fatalf("stored %d rows, want %d", len(s.stored), len(before))
	}
	for k, r := range s.stored {
		if !reflect.DeepEqual(r, before[k]) {
			t.Errorf("row %s was rewritten", k)
		}
	}
}

func TestPullPartialUnchangedLeavesRowsWhenClockMoves(t *testing.T) {
	t.Parallel()
	s := seed(1, 10)
	b := newFake(100)
	b.opt = func(_ int, cs []broker.Contract) ([]broker.Quote, error) {
		qs := okQuotes(b.clk, cs)
		for i := range 6 {
			qs[i] = broker.Quote{Contract: cs[i], Status: broker.StatusOK, Bid: qs[i].Bid, ReceivedAt: b.clk.Now()}
		}
		return qs, nil
	}
	j := newPull(t, s, b)
	runAll(t, j)
	before := map[string]contracts.OptionOpen{}
	maps.Copy(before, s.stored)
	b.clk.Advance(time.Minute)
	res := runAll(t, j)
	if res.Err == nil || res.Err.Kind() != contracts.Permanent {
		t.Fatalf("second run: %v, want Permanent", res.Err)
	}
	for k, r := range s.stored {
		if !reflect.DeepEqual(r, before[k]) {
			t.Errorf("row %s was rewritten by the Permanent attempt", k)
		}
	}
}
