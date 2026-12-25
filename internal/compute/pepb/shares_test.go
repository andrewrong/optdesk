package pepb_test

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/gonumstats"
	"github.com/andrewrong/optdesk/internal/compute/pepb"
	"github.com/andrewrong/optdesk/internal/compute/pepbapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// reportFacts is a cover count of 100 filed on coverDay and a 10-K (income and equity) filed 2023-02-01.
func reportFacts(coverDay string) []contracts.FundamentalFact {
	return []contracts.FundamentalFact{
		cover("c1", coverDay, "100"),
		income("10-K", "k1", "2023-02-01", "2022-01-01", "2022-12-31", "1000"),
		equity("k1", "2023-02-01", "2022-12-31", "5000"),
	}
}

func TestSharesStaleNoRatio(t *testing.T) {
	// covers: A1
	t.Parallel()
	bars := series("2023-02-02", 10, flat("50"))

	// 2021-12-27 is 401 days before 2023-02-01.
	r := runLast(reportFacts("2021-12-27"), bars)
	for _, x := range []pepbapi.Reading{r.PE, r.PB} {
		mustEq(t, x.Kind+" state", x.State, pepbapi.StateMissing)
		mustEq(t, x.Kind+" reason", x.Reason, "shares_stale")
		mustEq(t, x.Kind+" ratio", x.Ratio, "")
		if !strings.Contains(x.Text, "filed 2021-12-27") {
			t.Fatalf("%s text = %q, want the filed day of the share count", x.Kind, x.Text)
		}
	}

	// 400 days is not over the limit.
	r = runLast(reportFacts("2021-12-28"), bars)
	mustEq(t, "400 days PE state", r.PE.State, pepbapi.StateOK)
	mustEq(t, "400 days PB state", r.PB.State, pepbapi.StateOK)

	// The rule holds on every stored day: the window starts when a new count is filed.
	later := append(reportFacts("2021-12-27"), cover("c2", "2023-02-08", "100"))
	r = runLast(later, bars)
	mustEq(t, "PE from", string(r.PE.WindowFrom), "2023-02-08")
	mustEq(t, "PB from", string(r.PB.WindowFrom), "2023-02-08")
}

func TestSharesFreshRatioUnchanged(t *testing.T) {
	t.Parallel()
	r := runLast(baseFacts(), series("2023-02-02", 10, flat("50")))
	mustEq(t, "PE state", r.PE.State, pepbapi.StateOK)
	mustEq(t, "PE", r.PE.Ratio, "5.0")
	mustEq(t, "PB state", r.PB.State, pepbapi.StateOK)
	mustEq(t, "PB", r.PB.Ratio, "1.0")
}

func TestRatioRoundedToZeroUnavailable(t *testing.T) {
	// covers: A4
	t.Parallel()
	facts := []contracts.FundamentalFact{
		cover("k1", "2023-02-01", "1"),
		income("10-K", "k1", "2023-02-01", "2022-01-01", "2022-12-31", "1000"),
		equity("k1", "2023-02-01", "2022-12-31", "5000"),
	}
	r := runLast(facts, series("2023-02-02", 10, flat("1")))
	for _, x := range []pepbapi.Reading{r.PE, r.PB} {
		mustEq(t, x.Kind+" state", x.State, pepbapi.StateMissing)
		mustEq(t, x.Kind+" reason", x.Reason, "share_count_implausible")
		mustEq(t, x.Kind+" ratio", x.Ratio, "")
	}
	// 50 x 1 / 1000 is 0.05, which rounds to 0.1: it is shown.
	r = runLast(facts, series("2023-02-02", 10, flat("50")))
	mustEq(t, "PE", r.PE.Ratio, "0.1")
	// PB is 50 x 1 / 5000, which rounds to 0.0: only PB is unavailable.
	mustEq(t, "PB reason", r.PB.Reason, "share_count_implausible")
}

func TestFundHasNoRatio(t *testing.T) {
	// covers: A3
	t.Parallel()
	sic := func(code string) contracts.FundamentalFact {
		return fact("sec", "StandardIndustrialClassification", "sic", "submissions", "s1", "2023-02-05", "", "2023-02-05", code)
	}
	bars := series("2023-02-02", 10, flat("50"))
	in := func(facts []contracts.FundamentalFact, fund bool) pepbapi.Result {
		return pepb.New(gonumstats.New())(pepbapi.Input{Facts: facts, Bars: bars, Today: lastDay(bars), Fund: fund})
	}
	for name, r := range map[string]pepbapi.Result{
		"commodity trust by SIC": in(append(baseFacts(), sic("6221")), false),
		"fund by the caller":     in(baseFacts(), true),
	} {
		for _, x := range []pepbapi.Reading{r.PE, r.PB} {
			mustEq(t, name+" "+x.Kind+" state", x.State, pepbapi.StateMissing)
			mustEq(t, name+" "+x.Kind+" reason", x.Reason, "not_a_company")
			mustEq(t, name+" "+x.Kind+" ratio", x.Ratio, "")
			if len(x.History) != 0 {
				t.Fatalf("%s %s history = %v", name, x.Kind, x.History)
			}
		}
	}
	// Another SIC is a company.
	r := in(append(baseFacts(), sic("6331")), false)
	mustEq(t, "insurer PE", r.PE.Ratio, "5.0")
}
