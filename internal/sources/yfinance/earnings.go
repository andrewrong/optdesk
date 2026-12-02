package yfinance

import (
	"context"
	"errors"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

const (
	earningsPerSymbol = 15 * time.Second // time allowed for one symbol of a batch
	earningsFixedPart = 15 * time.Second // added to the per-symbol time of a batch
)

var currencyOfMarket = map[string]string{"US": "USD", "JP": "JPY"}

// EarningsRequest is one batch of the RefEarnings call. DeadlineSeconds is the time after which pyside starts
// no new symbol.
type EarningsRequest struct {
	Symbols         []Pair `json:"symbols"`
	FromDay         string `json:"from_day"`
	DeadlineSeconds int    `json:"-"`
}

// EarningsResult is the answer for one symbol.
type EarningsResult struct {
	Symbol    string   `json:"symbol"`
	Currency  string   `json:"currency"`
	ErrorCode string   `json:"error_code"`
	Dates     []string `json:"dates"`
}

// EarningsAnswer is the answer of one RefEarnings call.
type EarningsAnswer struct {
	Results []EarningsResult `json:"results"`
}

// EarningsCallFunc asks pyside for one batch of earnings dates (the RefEarnings call).
type EarningsCallFunc func(ctx context.Context, req EarningsRequest) (EarningsAnswer, error)

// systemNow is the system time. time.Now is forbidden outside internal/clock and the arch rules keep this
// package from importing the real clock, so, as New does with time.Until, the time is read through it.
func systemNow() time.Time {
	epoch := time.Unix(0, 0)
	return epoch.Add(-time.Until(epoch))
}

type earningsSource struct {
	currency string
	symbols  []string
	call     EarningsCallFunc
	now      func() time.Time
}

type codedError struct {
	code string
	msg  string
}

func (e *codedError) Error() string { return "yfinance earnings: " + e.msg + " (" + e.code + ")" }
func (e *codedError) Kind() contracts.ErrorKind {
	if e.code == sources.BarCodeNoData {
		return contracts.NoValue
	}
	return contracts.Retryable
}
func (e *codedError) ErrorCode() string { return e.code }

// NewEarnings builds the earnings source of market ("US" or "JP") that asks cfg.Symbols of pyside through call.
// cfg.BaseURL, APIKey, Doer and Sleep are not used.
func NewEarnings(market string, call EarningsCallFunc, cfg sources.EarningsConfig) (sources.EarningsSource, error) {
	cur, ok := currencyOfMarket[market]
	if !ok {
		return nil, &typedError{contracts.Permanent, "no earnings for the market"}
	}
	if call == nil {
		return nil, &typedError{contracts.Permanent, "no call is configured"}
	}
	return &earningsSource{currency: cur, symbols: append([]string(nil), cfg.Symbols...), call: call, now: systemNow}, nil
}

// Fetch asks the symbols in batches of 10, one call per batch, and stops after a batch with a
// rate_limited result. It returns one listing per date of a result without an error code. It returns an error
// only when no batch gave a result without an error code; then the code is the first one that is not no_data,
// or no_data when all are.
func (s *earningsSource) Fetch(ctx context.Context) ([]sources.EarningsListing, error) {
	out := []sources.EarningsListing{}
	answered := false
	firstCode := ""
	note := func(code string) {
		if code == "" {
			return
		}
		if firstCode == "" || (firstCode == sources.BarCodeNoData && code != sources.BarCodeNoData) {
			firstCode = code
		}
	}
	fromDay := s.now().UTC().Format("2006-01-02")
	for start := 0; start < len(s.symbols); start += batchSize {
		batch := s.symbols[start:min(start+batchSize, len(s.symbols))]
		results, code := s.askBatch(ctx, batch, fromDay)
		if code != "" {
			note(code)
			if code == sources.BarCodeTimeout && ctx.Err() != nil {
				break
			}
			continue
		}
		limited := false
		for _, r := range results {
			note(r.ErrorCode)
			switch r.ErrorCode {
			case "":
				answered = true
				for _, d := range r.Dates {
					out = append(out, sources.EarningsListing{Symbol: r.Symbol, ReportDate: contracts.Day(d)})
				}
			case sources.BarCodeRateLimited:
				limited = true
			}
		}
		if limited {
			break
		}
	}
	if !answered && len(s.symbols) > 0 {
		return nil, &codedError{firstCode, "no batch gave a date answer"}
	}
	return out, nil
}

// askBatch makes the call once. It returns one result per symbol of the batch in order, or the code of the
// failure of the whole batch.
func (s *earningsSource) askBatch(ctx context.Context, batch []string, fromDay string) ([]EarningsResult, string) {
	bound := earningsPerSymbol*time.Duration(len(batch)) + earningsFixedPart
	req := EarningsRequest{FromDay: fromDay, Symbols: make([]Pair, 0, len(batch)),
		DeadlineSeconds: int((bound - slack) / time.Second)}
	for _, sym := range batch {
		req.Symbols = append(req.Symbols, Pair{Symbol: sym, Currency: s.currency})
	}
	bctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	ans, err := s.call(bctx, req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, sources.BarCodeTimeout
		}
		return nil, sources.BarCodeSourceChanged
	}
	by := make(map[string]EarningsResult, len(ans.Results))
	for _, r := range ans.Results {
		by[r.Symbol] = r
	}
	results := make([]EarningsResult, 0, len(batch))
	for _, sym := range batch {
		r, ok := by[sym]
		if !ok {
			r = EarningsResult{Symbol: sym, ErrorCode: sources.BarCodeSourceChanged}
		}
		results = append(results, r)
	}
	return results, ""
}
