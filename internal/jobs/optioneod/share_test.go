package optioneod

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// shareBroker shapes the option quotes of the fake broker: shape sees how often the contract was asked, this time
// included. fail, when set, answers the error of the n-th option snapshot call instead.
type shareBroker struct {
	*fakeBroker
	shape func(nth int, c broker.Contract, q *broker.Quote)
	fail  func(call int) error
	asked map[int64]int
	calls [][]int64 // the con_ids of every option snapshot call
}

func (b *shareBroker) Snapshot(ctx context.Context, kind broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	qs, err := b.fakeBroker.Snapshot(ctx, kind, cs)
	if err != nil || kind == broker.KindSnapshot {
		return qs, err
	}
	ids := make([]int64, len(cs))
	for i, c := range cs {
		ids[i] = c.ConID
	}
	b.calls = append(b.calls, ids)
	if b.fail != nil {
		if err := b.fail(len(b.calls)); err != nil {
			return nil, err
		}
	}
	for i, c := range cs {
		b.asked[c.ConID]++
		if b.shape != nil {
			b.shape(b.asked[c.ConID], c, &qs[i])
		}
	}
	return qs, nil
}

// shareRig runs TEST with the 20 contracts of the strikes 96 to 105 and the rule of the three market manifests.
func shareRig(t *testing.T, chunk string) (*rig, *shareBroker) {
	t.Helper()
	r := newRig(t, "2026-11-06 11:00")
	toml := strings.Replace(runToml, "max_strikes_per_side = 1\nchunk = 2",
		"max_strikes_per_side = 10\nchunk = "+chunk+"\nanswered_share = 0.95\nhistory_days = 5", 1)
	j, err := build([]byte(toml), r.b, r.res, r.w, r.clk)
	if err != nil {
		t.Fatal(err)
	}
	r.job = j
	r.b.chains[0].Strikes = []string{"96", "97", "98", "99", "100", "101", "102", "103", "104", "105"}
	sb := &shareBroker{fakeBroker: r.b, asked: map[int64]int{}}
	r.job.b = sb
	return r, sb
}

// silence is a quote of which no field arrived.
func silence(q *broker.Quote) {
	q.Bid, q.Ask, q.Last, q.UndPrice = nil, nil, nil, nil
}

// silentStrikes silences the contracts of the strikes, every time they are asked.
func silentStrikes(strikes ...string) func(int, broker.Contract, *broker.Quote) {
	return func(_ int, c broker.Contract, q *broker.Quote) {
		for _, s := range strikes {
			if c.Strike+c.Right == s {
				silence(q)
			}
		}
	}
}

// presentByRate is the judgement the reconciler makes of a run without an error.
func presentByRate(r *rig, res contracts.JobResult) bool {
	return float64(res.Returned-res.Usable) <= r.job.MissingRateMax()*float64(res.Returned)
}

func TestEodStockAtShareIsDone(t *testing.T) {
	// covers: A1
	t.Parallel()
	r, sb := shareRig(t, "50")
	sb.shape = silentStrikes("96C")
	res := r.run(testDay, testKey)
	if res.Err != nil || res.Returned != 20 || res.Usable != 19 {
		t.Fatalf("result %+v, want 19 of 20 answered and no error", res)
	}
	if !presentByRate(r, res) {
		t.Fatalf("19 of 20 answered leaves the key missing: rate %v", r.job.MissingRateMax())
	}
	if len(sb.calls) != 1 {
		t.Fatalf("asked %d times, want once", len(sb.calls))
	}
}

func TestEodUnderShareAsksUnansweredOnce(t *testing.T) {
	// covers: A2
	t.Parallel()
	r, sb := shareRig(t, "50")
	// 2 of 20 are silent (90%); one of them answers the second ask, the other never does.
	quiet := silentStrikes("96C")
	sb.shape = func(nth int, c broker.Contract, q *broker.Quote) {
		quiet(nth, c, q)
		if nth == 1 && c.Strike+c.Right == "97P" {
			silence(q)
		}
	}
	res := r.run(testDay, testKey)
	if res.Err != nil || res.Returned != 20 || res.Usable != 19 {
		t.Fatalf("result %+v, want 19 of 20 answered after the second ask", res)
	}
	want := []int64{conID(broker.Contract{Strike: "96", Right: "C", Expiry: "20261106"}), conID(broker.Contract{Strike: "97", Right: "P", Expiry: "20261106"})}
	if len(sb.calls) != 2 || !slices.Equal(sb.calls[1], want) {
		t.Fatalf("asked %v, want a second call of %v only", sb.calls, want)
	}
}

// endsForGood fails unless res is the end of a key the runner does not run again: a permanent data fact.
func endsForGood(t *testing.T, res contracts.JobResult, ratio string) {
	t.Helper()
	if kindOf(res) != contracts.Permanent {
		t.Fatalf("result %+v, want a permanent end", res)
	}
	var fact interface{ DataFact() bool }
	if !errors.As(res.Err, &fact) || !fact.DataFact() {
		t.Fatalf("error %v is read as a fault, which catch-up runs again", res.Err)
	}
	if !strings.Contains(res.Err.Error(), ratio) {
		t.Fatalf("error %q does not give the ratio %s", res.Err, ratio)
	}
}

// staysOpen fails unless res leaves the key to a later run, and names the ratio.
func staysOpen(t *testing.T, res contracts.JobResult, ratio string) {
	t.Helper()
	if kindOf(res) != contracts.Retryable {
		t.Fatalf("result %+v, want retryable: not every unanswered contract was asked again", res)
	}
	if !strings.Contains(res.Err.Error(), ratio) {
		t.Fatalf("error %q does not give the ratio %s", res.Err, ratio)
	}
}

func TestEodEndsAfterOneExtraRound(t *testing.T) {
	t.Parallel()
	t.Run("still under after the second ask", func(t *testing.T) {
		// covers: A5
		t.Parallel()
		r, sb := shareRig(t, "50")
		sb.shape = silentStrikes("96C", "96P", "97C", "97P")
		endsForGood(t, r.run(testDay, testKey), "TEST 16/20 (80.0%)")
		if len(sb.calls) != 2 || len(sb.calls[1]) != 4 {
			t.Fatalf("asked %v, want one second call of the 4 silent contracts", sb.calls)
		}
	})
	t.Run("the extra ask fails at the broker", func(t *testing.T) {
		// covers: A2
		t.Parallel()
		r, sb := shareRig(t, "10")
		sb.fail = func(call int) error {
			if call > 1 {
				return &kindErr{contracts.Retryable}
			}
			return nil
		}
		staysOpen(t, r.run(testDay, testKey), "TEST 10/20 (50.0%)")
	})
	t.Run("the rows of the extra ask are not stored", func(t *testing.T) {
		// covers: A2
		t.Parallel()
		r, sb := shareRig(t, "50")
		sb.shape = silentStrikes("96C", "96P", "97C", "97P")
		sb.fail = func(call int) error {
			if call == 2 {
				r.w.err = errors.New("store down")
			}
			return nil
		}
		staysOpen(t, r.run(testDay, testKey), "TEST 16/20 (80.0%)")
	})
	t.Run("the failed chunk answers the second time", func(t *testing.T) {
		// covers: A5
		t.Parallel()
		r, sb := shareRig(t, "10")
		sb.fail = func(call int) error {
			if call == 2 {
				return &kindErr{contracts.Retryable}
			}
			return nil
		}
		if res := r.run(testDay, testKey); res.Err != nil || res.Usable != 20 {
			t.Fatalf("result %+v, want all 20 answered", res)
		}
	})
	t.Run("the budget is spent after a chunk was pulled", func(t *testing.T) {
		// covers: A2
		t.Parallel()
		r, sb := shareRig(t, "10")
		r.b.afterSnap = func(int) { r.clk.Advance(9 * time.Minute) }
		staysOpen(t, r.run(testDay, testKey), "TEST 10/20 (50.0%)")
		if len(sb.calls) != 1 {
			t.Fatalf("asked %d times after the budget was spent", len(sb.calls)-1)
		}
	})
}

// nobody is a live quote whose bid and ask are both the invalid sentinel: the broker answered, nobody quotes it.
func nobody(q *broker.Quote) {
	silence(q)
	q.MarketDataType = 1
	q.Missing = []broker.MissingField{{Field: "bid", Reason: broker.MissingInvalid}, {Field: "ask", Reason: broker.MissingInvalid}}
}

func codeOf(r contracts.OptionEod) string {
	if r.ErrorCode == nil {
		return ""
	}
	return *r.ErrorCode
}

func TestEodNoQuoteIsAnswered(t *testing.T) {
	// covers: A3
	t.Parallel()
	r, sb := shareRig(t, "50")
	sb.shape = func(_ int, c broker.Contract, q *broker.Quote) {
		switch c.Strike + c.Right {
		case "96C", "96P", "97C":
			nobody(q)
		case "97P":
			silence(q)
		}
	}
	res := r.run(testDay, testKey)
	if res.Err != nil || res.Returned != 20 || res.Usable != 19 || len(sb.calls) != 1 {
		t.Fatalf("result %+v after %d calls, want 19 of 20 answered at once", res, len(sb.calls))
	}
	coded := map[string]int{}
	for _, row := range r.w.all() {
		coded[codeOf(row)]++
	}
	if coded["NO_QUOTE"] != 3 || coded[""] != 17 {
		t.Fatalf("error codes %v, want NO_QUOTE on the 3 nobody quotes only", coded)
	}
}

// TestEodNoQuoteIsAnsweredOnRecordedRows gives the 20 contracts of a stock the shapes the rows of 12-22 had
// (testdata/eod_row_shapes.txt): a row with a bid, an ask or a last, and a contract that does not exist (200), are
// answered; a row with nothing or with an implied volatility only is not.
func TestEodNoQuoteIsAnsweredOnRecordedRows(t *testing.T) {
	// covers: A3
	t.Parallel()
	data, err := os.ReadFile("testdata/eod_row_shapes.txt")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")[1:]
	if len(lines) != 12 {
		t.Fatalf("%d shapes, want the 12 recorded ones", len(lines))
	}
	var shapes []func(*broker.Quote)
	answered := 0
	for _, line := range lines {
		f := strings.Split(line, "\t") // status, error_code, bid, ask, last, iv, count
		if f[1] == "200" || f[2] == "t" || f[3] == "t" || f[4] == "t" {
			answered++
		}
		shapes = append(shapes, func(q *broker.Quote) {
			silence(q)
			if f[1] == "200" {
				q.Status, q.ErrorCode = broker.StatusError, 200
				return
			}
			for i, p := range []**float64{&q.Bid, &q.Ask, &q.Last, &q.ImpliedVol} {
				if f[2+i] == "t" {
					*p = new(0.5)
				}
			}
		})
	}
	r, sb := shareRig(t, "50")
	var order []int64
	sb.shape = func(nth int, c broker.Contract, q *broker.Quote) {
		if nth == 1 {
			order = append(order, c.ConID)
		}
		if i := slices.Index(order, c.ConID); i < len(shapes) {
			shapes[i](q)
		}
	}
	res := r.run(testDay, testKey)
	want := 20 - len(shapes) + answered
	if res.Returned != 20 || res.Usable != want {
		t.Fatalf("result %+v, want %d of 20 answered", res, want)
	}
	if len(sb.calls) != 2 || len(sb.calls[1]) != 20-want {
		t.Fatalf("asked %v, want the %d unanswered again", sb.calls, 20-want)
	}
}

// storedRows is the reader of the rows of earlier sessions.
type storedRows []contracts.OptionEod

func (s storedRows) OptionEod(_ context.Context, underlyingID int64, from, to contracts.Day) ([]contracts.OptionEod, error) {
	var out []contracts.OptionEod
	for _, r := range s {
		d := contracts.Day(r.SessionDay.Format(time.DateOnly))
		if int64(r.UnderlyingID) == underlyingID && d >= from && d <= to {
			out = append(out, r)
		}
	}
	return out, nil
}

// add stores the row of one TEST contract of 2026-11-06 on day.
func (s *storedRows) add(day, strike, right string, status int, bid *float64) {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	*s = append(*s, contracts.OptionEod{SessionDay: types.SerializableDate{Time: d}, UnderlyingID: 1000001 + 5000000,
		InstrumentID: int(conID(broker.Contract{Strike: strike, Right: right, Expiry: "20261106"})) + 5000000, Status: status, Bid: bid})
}

func TestEodSilentContractWithoutQuoteHistory(t *testing.T) {
	// covers: A4
	t.Parallel()
	var h storedRows
	// The five trading days before Friday 2026-11-06.
	for _, day := range []string{"2026-10-30", "2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05"} {
		h.add(day, "105", "C", 1, new(1.0))
		h.add(day, "96", "C", 2, nil) // never quoted
		h.add(day, "96", "P", 2, nil) // quoted once, below
		h.add(day, "97", "P", 2, nil) // quoted before the five days only
		h.add(day, "98", "C", 5, nil) // errors only: they say nothing
	}
	h.add("2026-11-02", "96", "P", 1, new(1.0))
	h.add("2026-10-29", "97", "P", 1, new(1.0))
	h.add("2026-11-06", "96", "C", 1, new(1.0)) // today is no history
	r, sb := shareRig(t, "50")
	if _, err := WithHistory(r.job, h); err != nil {
		t.Fatal(err)
	}
	sb.shape = silentStrikes("96C", "96P", "97C" /* no history */, "97P", "98C")
	res := r.run(testDay, testKey)
	if res.Returned != 20 || res.Usable != 17 {
		t.Fatalf("result %+v, want 17 of 20 answered", res)
	}
	coded := map[int]bool{}
	for _, row := range r.w.all() {
		if codeOf(row) == "NO_QUOTE" {
			coded[row.InstrumentID-5000000] = true
		}
	}
	nq := func(strike, right string) bool {
		return coded[int(conID(broker.Contract{Strike: strike, Right: right, Expiry: "20261106"}))]
	}
	if len(coded) != 2 || !nq("96", "C") || !nq("97", "P") {
		t.Fatalf("NO_QUOTE on %v, want 96C and 97P only", coded)
	}
	if len(sb.calls) != 2 || len(sb.calls[1]) != 3 {
		t.Fatalf("asked %v, want the 3 unanswered again", sb.calls)
	}
}

// The two ways a stock failed before any contract was pulled on 12-22 (testdata/eod_capture_runs.txt): no price of
// the stock and no chain list in time. Both stay retryable under the share rule. A6 is existing behaviour.
func TestEodPriceOrChainFailureStaysRetryable(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/eod_capture_runs.txt")
	if err != nil {
		t.Fatal(err)
	}
	var price, chain int
	for line := range strings.SplitSeq(string(data), "\n") {
		switch {
		case strings.Contains(line, "\tretryable\t") && strings.Contains(line, "no price of"):
			price++
		case strings.Contains(line, "\tretryable\t") && strings.Contains(line, "list chains: DeadlineExceeded"):
			chain++
		}
	}
	if price == 0 || chain == 0 {
		t.Fatalf("recorded failures: %d of the price, %d of the chains", price, chain)
	}
	for name, breaks := range map[string]func(*rig, *shareBroker){
		"no price":      func(r *rig, _ *shareBroker) { r.b.price = nil },
		"no chain list": func(r *rig, _ *shareBroker) { r.b.chainErr = &kindErr{contracts.Retryable} },
		"no quote of any contract": func(_ *rig, sb *shareBroker) {
			sb.fail = func(int) error { return &kindErr{contracts.Retryable} }
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, sb := shareRig(t, "50")
			breaks(r, sb)
			if res := r.run(testDay, testKey); kindOf(res) != contracts.Retryable {
				t.Fatalf("result %+v, want retryable", res)
			}
		})
	}
}
