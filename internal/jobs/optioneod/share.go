package optioneod

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// The rule of the close pull, US, index and JP alike: a stock whose answered share of its contracts reaches
// answered_share is done; the unanswered contracts of a stock under it are asked once more. A stock still under it ends
// for good only when that extra ask was made and its rows stored; else the key stays Retryable.

// codeNoQuote is the error code of a row of a contract nobody quotes, the code option_open writes.
const codeNoQuote = "NO_QUOTE"

// codeNotListed is the broker's error code of a contract that does not exist.
const codeNotListed = "200"

// answeredRow reports whether the broker answered the contract: a bid, an ask or a last price, nobody quotes it, or
// it does not exist. A row with no field and no code, a timeout, a disconnect or an error is not answered.
func answeredRow(r contracts.OptionEod) bool {
	if r.ErrorCode != nil && (*r.ErrorCode == codeNoQuote || *r.ErrorCode == codeNotListed) {
		return true
	}
	return r.Status == statusOK && (r.Bid != nil || r.Ask != nil || r.Last != nil)
}

// markAnswered writes on row the code that says why a quote without a price is an answer: the rule of option_open for
// NO_QUOTE (a live quote with no error whose bid and ask are both the invalid sentinel), and 200.
func markAnswered(q broker.Quote, row *contracts.OptionEod) {
	var code string
	switch {
	case q.ErrorCode == 200:
		code = codeNotListed
	case (q.Status == broker.StatusOK || q.Status == broker.StatusPartial) && q.MarketDataType == 1 && q.ErrorCode == 0 &&
		q.Bid == nil && q.Ask == nil && invalid(q, "bid") && invalid(q, "ask"):
		code = codeNoQuote
	default:
		return
	}
	row.ErrorCode = &code
}

func invalid(q broker.Quote, field string) bool {
	return slices.ContainsFunc(q.Missing, func(m broker.MissingField) bool {
		return m.Field == field && m.Reason == broker.MissingInvalid
	})
}

// answer is what the last ask of a contract brought.
type answer struct {
	quote    broker.Quote
	row      contracts.OptionEod
	answered bool
}

// answers is the last answer of the contracts of one key, by con_id.
type answers struct {
	expected int // the contracts to pull
	last     map[int64]answer
	refused  map[int64]bool // contracts the instrument store refused: they cannot be asked
	notAsked bool           // the extra ask of an unanswered contract was not made or its row not stored
}

func newAnswers(listed []broker.Contract) *answers {
	return &answers{expected: len(listed), last: map[int64]answer{}, refused: map[int64]bool{}}
}

// refuse records a refused contract. A nil a records nothing.
func (a *answers) refuse(conID int64) {
	if a != nil {
		a.refused[conID] = true
	}
}

func (a *answers) add(conID int64, q broker.Quote, row contracts.OptionEod) {
	a.last[conID] = answer{quote: q, row: row, answered: answeredRow(row)}
}

// counts is the number of answered contracts and of those with both a bid and an ask.
func (a *answers) counts() (answered, bothSides int) {
	for _, x := range a.last {
		if x.answered {
			answered++
		}
		if x.row.Bid != nil && x.row.Ask != nil {
			bothSides++
		}
	}
	return answered, bothSides
}

// under reports whether the answered contracts are under share of the expected ones.
func (a *answers) under(share float64) bool {
	answered, _ := a.counts()
	return a.expected > 0 && float64(answered)/float64(a.expected) < share
}

// askAgain asks the unanswered contracts of listed once more, in chunks, through ask. A failed chunk leaves its
// contracts as they were and never fails the key; it stops when the budget is spent. It reports whether every one of
// them was asked and its row stored.
func (r *runState) askAgain(listed []broker.Contract, tl *tally, ask func([]broker.Contract) contracts.TypedError) bool {
	var again []broker.Contract
	for _, c := range listed {
		if !tl.answers.last[c.ConID].answered && !tl.answers.refused[c.ConID] {
			again = append(again, c)
		}
	}
	all := true
	for i := 0; i < len(again); i += r.j.m.Chunk {
		err := r.checkBudget()
		if err == nil {
			err = ask(again[i:min(i+r.j.m.Chunk, len(again))])
		}
		if err != nil {
			all = false
			r.j.log().Warn("optioneod: unanswered contracts not asked again", "job", r.j.m.ID, "err", err.Error())
		}
	}
	return all
}

// tallyAnswers counts the last answer of every contract of listed, in order. A contract is collected when its row is
// usable, or under the share rule when it is answered.
func (t *tally) tallyAnswers(listed []broker.Contract, byShare bool) {
	for _, c := range listed {
		x, ok := t.answers.last[c.ConID]
		if !ok {
			continue
		}
		t.add(x.quote, x.row.Status)
		if (byShare && x.answered) || (!byShare && x.row.Status == statusOK) {
			t.collect(c.ConID)
		}
	}
}

// pulledInPart reports whether a failed chunk leaves the key to be judged by its share: the broker failed or the
// budget was spent after some contracts of the key were pulled. Before that the key fails and may run again.
func (r *runState) pulledInPart(tl *tally) bool {
	return r.j.m.AnsweredShare > 0 && tl.unasked && len(tl.answers.last) > 0
}

// underShareError ends a key whose stocks stayed under the answered share. It is a data fact, so that neither the
// runner nor catch-up pulls the whole stock again.
type underShareError struct {
	share  float64
	stocks []string
	// missing is the number of contracts of those stocks without an answer.
	missing int
}

// Missing is the number of contracts the stocks under the share have no answer for.
func (e *underShareError) Missing() int { return e.missing }

func (e *underShareError) Error() string {
	return fmt.Sprintf("ended under the answered share %.2f: %s", e.share, strings.Join(e.stocks, ", "))
}

func (e *underShareError) Kind() contracts.ErrorKind { return contracts.Permanent }

// DataFact marks the end as what the broker answered, not a fault.
func (e *underShareError) DataFact() bool { return true }

// notAllAskedError leaves open a key whose stocks are under the answered share while a contract without an answer was
// not sent again. It is no data fact.
type notAllAskedError struct{ under *underShareError }

// Missing is the number of contracts the stocks under the share have no answer for.
func (e *notAllAskedError) Missing() int { return e.under.missing }

func (e *notAllAskedError) Error() string {
	return fmt.Sprintf("option_eod: under the answered share %.2f and not all asked again "+
		"(broker unavailable, budget spent or rows not stored): %s", e.under.share, strings.Join(e.under.stocks, ", "))
}

func (e *notAllAskedError) Kind() contracts.ErrorKind { return contracts.Retryable }

// settleShare makes the counts of the key its contracts and the answered ones, and writes the line of the stock.
func (r *runState) settleShare(u underlying, res *contracts.JobResult, before contracts.JobResult, a *answers) {
	res.Returned = before.Returned + a.expected
	answered, bothSides := a.counts()
	res.Usable = before.Usable + answered
	r.j.log().Info("optioneod: stock answered", "job", r.j.m.ID, "symbol", u.Symbol,
		"expected", a.expected, "answered", answered, "both_sides", bothSides)
	if a.under(r.j.m.AnsweredShare) {
		r.notAsked = r.notAsked || a.notAsked
		r.missing += a.expected - answered
		r.short = append(r.short, fmt.Sprintf("%s %d/%d (%.1f%%)", u.Symbol, answered, a.expected,
			100*float64(answered)/float64(a.expected)))
	}
}

// StoredShare judges the stock symbol on day by what is stored, without asking the broker: the contracts with an answer
// among those of its rows of the day, and among asked and answered of its run records, whichever says more. met says
// the answered share of the run of the key is reached.
func (j *job) StoredShare(ctx context.Context, day contracts.Day, symbol string, asked, answered int,
) (gotAnswered, expected int, met bool, err error) {
	if u, ok := j.underlyingOf(symbol); ok && j.history != nil {
		id, err := j.res.ResolveInstrument(ctx,
			store.Identifier{Scheme: "ibkr_conid", Value: strconv.FormatInt(u.ConID, 10)}, u.spec(), nil)
		if err != nil {
			return 0, 0, false, fmt.Errorf("instrument of %s: %w", symbol, err)
		}
		rows, err := j.history.OptionEod(ctx, id, day, day)
		if err != nil {
			return 0, 0, false, fmt.Errorf("stored rows of %s: %w", symbol, err)
		}
		n := 0
		for _, row := range rows {
			if answeredRow(row) {
				n++
			}
		}
		asked, answered = max(asked, len(rows)), max(answered, n)
	}
	return answered, asked, answered > 0 && float64(answered) >= j.m.AnsweredShare*float64(asked), nil
}
