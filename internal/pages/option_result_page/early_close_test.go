package option_result_page_test

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optionresultapi"
)

type fakeEarlyClose struct{}

func (fakeEarlyClose) Summarise(optionresultapi.Input) optionresultapi.Review {
	return optionresultapi.Review{
		EarlyVsHold: optionresultapi.EarlyVsHold{
			Trades: []optionresultapi.EarlyTrade{
				{Underlying: "N225", Right: "P", Strike: "6000", Expiry: "2026-11-06", Currency: "JPY",
					Realized: "100.0000", Close: "6401.0000", Hold: "-200.0000", Diff: "300.0000"},
				{Underlying: "PDD", Right: "P", Strike: "100", Expiry: "2026-11-06", Currency: "USD",
					Realized: "100.0000", Close: "1234.5000", Hold: "-200.0000", Diff: "300.0000"},
			},
		},
	}
}

func TestEarlyCloseFormatted(t *testing.T) {
	t.Parallel()
	// covers: A1
	c, _ := testConfig(t, "result_ok.json")
	c.Ledgers = func() compute.OptionLedger { return reviewLedger{} }
	c.Review = func() optionresultapi.Reviewer { return fakeEarlyClose{} }
	m := buildMap(t, c, "main")
	b, _ := jsonText(m)
	for _, want := range []string{`"¥6,401"`, `"$1,234.50"`} {
		if !strings.Contains(b, want) {
			t.Errorf("early table lacks close cell %s in %s", want, b)
		}
	}
	if strings.Contains(b, "6401.0000") || strings.Contains(b, "1234.5000") {
		t.Errorf("raw close text still on the page: %s", b)
	}
}
