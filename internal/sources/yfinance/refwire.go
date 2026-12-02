package yfinance

import (
	"github.com/andrewrong/optdesk/internal/contracts"
	pb "github.com/andrewrong/optdesk/internal/contracts/genpb"
)

// The conversions between the batch types of this package and the RefBars/RefEarnings messages of pyside.

func toRefPairs(in []Pair) []*pb.RefPair {
	out := make([]*pb.RefPair, len(in))
	for i, p := range in {
		out[i] = &pb.RefPair{Symbol: p.Symbol, Currency: p.Currency}
	}
	return out
}

// ToRefBarsRequest is the wire form of r.
func ToRefBarsRequest(r BarsRequest) *pb.RefBarsRequest {
	return &pb.RefBarsRequest{
		Pairs: toRefPairs(r.Pairs), FromDay: string(r.FromDay), ToDay: string(r.ToDay),
		WithActions: r.WithActions, Adjusted: r.Adjusted, DeadlineSeconds: float64(r.DeadlineSeconds),
	}
}

func fromRefActions(in []*pb.RefAction) []BarsAction {
	out := make([]BarsAction, len(in))
	for i, a := range in {
		out[i] = BarsAction{Day: contracts.Day(a.GetDay()), Value: a.GetValue()}
	}
	return out
}

// FromRefBarsResponse is the batch answer in resp.
func FromRefBarsResponse(resp *pb.RefBarsResponse) BarsAnswer {
	out := BarsAnswer{Results: make([]BarsResult, 0, len(resp.GetResults()))}
	for _, r := range resp.GetResults() {
		bars := make([]BarsBar, len(r.GetBars()))
		for i, b := range r.GetBars() {
			bars[i] = BarsBar{
				SessionDay: contracts.Day(b.GetSessionDay()), Close: b.GetClose(), Open: b.GetOpen(), High: b.GetHigh(),
				Low: b.GetLow(), Volume: b.GetVolume(), AdjClose: b.GetAdjClose(),
			}
		}
		out.Results = append(out.Results, BarsResult{
			Symbol: r.GetSymbol(), Currency: r.GetCurrency(), ErrorCode: r.GetErrorCode(), Bars: bars,
			Dividends: fromRefActions(r.GetDividends()), Splits: fromRefActions(r.GetSplits()),
		})
	}
	return out
}

// ToRefEarningsRequest is the wire form of r.
func ToRefEarningsRequest(r EarningsRequest) *pb.RefEarningsRequest {
	return &pb.RefEarningsRequest{
		Symbols: toRefPairs(r.Symbols), FromDay: r.FromDay, DeadlineSeconds: float64(r.DeadlineSeconds),
	}
}

// FromRefEarningsResponse is the batch answer in resp.
func FromRefEarningsResponse(resp *pb.RefEarningsResponse) EarningsAnswer {
	out := EarningsAnswer{Results: make([]EarningsResult, 0, len(resp.GetResults()))}
	for _, r := range resp.GetResults() {
		out.Results = append(out.Results, EarningsResult{
			Symbol: r.GetSymbol(), Currency: r.GetCurrency(), ErrorCode: r.GetErrorCode(), Dates: r.GetDates(),
		})
	}
	return out
}
