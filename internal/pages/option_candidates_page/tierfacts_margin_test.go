package option_candidates_page

import (
	"reflect"
	"sync"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// fakeNotices answers a margin usage of 0.4000 for every alias and records what it was asked.
type fakeNotices struct {
	mu   sync.Mutex
	in   []compute.NoticeInput
	body func(compute.NoticeInput) compute.NoticeResult
}

func (f *fakeNotices) Evaluate(in compute.NoticeInput, _ compute.NoticeParams) compute.NoticeResult {
	f.mu.Lock()
	f.in = append(f.in, in)
	f.mu.Unlock()
	if f.body != nil {
		return f.body(in)
	}
	return compute.NoticeResult{Margin: &compute.MarginUsage{Source: in.Source, Current: "0.4000"}}
}

func marginAccount() *fakeAccount {
	vals := func(alias string) []store.AccountValue {
		return []store.AccountValue{
			{Alias: alias, SessionDay: "2026-11-09", Tag: "TotalCashValue", Value: "5000.00", Currency: "USD"},
			{Alias: alias, SessionDay: "2026-11-09", Tag: "NetLiquidation", Value: "100000", Currency: "USD"},
		}
	}
	return &fakeAccount{values: map[string][]store.AccountValue{"A/2026-11-09": vals("A"), "B/2026-11-09": vals("B"), "C/2026-11-09": vals("C")}}
}

func TestTierInputCarriesMargins(t *testing.T) {
	t.Parallel()
	n := &fakeNotices{}
	c := Config{
		Account: marginAccount(), Aliases: []string{"A", "B", "C"}, Notices: n,
		NoticeParams:  compute.NoticeParams{UsageWarn: "0.50", UsageAct: "0.70"},
		MarginSources: map[string]string{"A": "real", "B": "estimate", "C": "cash"},
	}
	f, err := factsOf(t, c)
	if err != nil {
		t.Fatal(err)
	}
	want := []optiontierapi.AccountMargin{
		{Alias: "A", Source: "real", NLV: "100000", Maint: "40000"},
		{Alias: "B", Source: "estimate", NLV: "100000", Maint: "40000"},
	}
	if !reflect.DeepEqual(f.in.Margins, want) {
		t.Errorf("Margins = %+v, want %+v", f.in.Margins, want)
	}
	if f.in.Params.UsageWarn != "0.50" || f.in.Params.UsageAct != "0.70" {
		t.Errorf("usage lines = %q, %q", f.in.Params.UsageWarn, f.in.Params.UsageAct)
	}
	if len(f.in.Accounts) != 3 {
		t.Errorf("the cash figures of every alias stay: %+v", f.in.Accounts)
	}
}

func TestTierInputMarginMissingFigure(t *testing.T) {
	t.Parallel()
	n := &fakeNotices{body: func(in compute.NoticeInput) compute.NoticeResult { return compute.NoticeResult{} }}
	c := Config{Account: marginAccount(), Aliases: []string{"A"}, Notices: n, MarginSources: map[string]string{"A": "real"}}
	f, err := factsOf(t, c)
	if err != nil {
		t.Fatal(err)
	}
	// With no usage figure the alias is still passed as a margin alias with no maintenance margin, so the
	// verdict is unknown and not a wrong cash answer.
	want := []optiontierapi.AccountMargin{{Alias: "A", Source: "real", NLV: "100000"}}
	if !reflect.DeepEqual(f.in.Margins, want) {
		t.Errorf("Margins = %+v, want %+v", f.in.Margins, want)
	}
}

func TestTierInputNoNoticesMeansCash(t *testing.T) {
	t.Parallel()
	c := Config{Account: marginAccount(), Aliases: []string{"A"}, MarginSources: map[string]string{"A": "real"}}
	f, err := factsOf(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.in.Margins) != 0 {
		t.Errorf("Margins = %+v", f.in.Margins)
	}
}
