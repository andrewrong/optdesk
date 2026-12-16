package structures_page

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// aliasRule evaluates to the result of the alias of its input.
type aliasRule struct {
	byAlias map[string]compute.StructureResult
}

func (a aliasRule) Evaluate(in compute.StructureInput, _ compute.StructureParams) compute.StructureResult {
	return a.byAlias[in.Alias]
}

func secondResult() compute.StructureResult {
	return compute.StructureResult{Structures: []compute.Structure{{
		ID: "second:T200:1", Alias: "second", Underlying: "WDC", Kind: "short_put", Decide: true, CaptureParam: "0.50",
		Legs:    []compute.StructureLeg{{Right: "P", Strike: "100", Expiry: "2026-11-20", Quantity: "-1", Multiplier: "100"}},
		Figures: compute.StructureFigures{EarnedShare: compute.FigureValue{Value: "0.100000"}},
	}}}
}

// overviewRig is the rig of three aliases: main and second hold options, empty holds none.
func overviewRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(compute.StructureResult{})
	r.cfg.Aliases = []string{"main", "second", "empty"}
	r.cfg.Structures = func() compute.OptionStructures {
		return aliasRule{byAlias: map[string]compute.StructureResult{
			"main": readResult(t, "list_ok"), "second": secondResult(), "empty": {}}}
	}
	r.cfg.Notices = func(context.Context, contracts.Day) (map[string]AccountNotice, error) {
		return map[string]AccountNotice{
			"main":   {MarginText: "main margin", ActCount: 1, WarnCount: 2},
			"second": {MarginText: "second margin x", ActCount: 3, WarnCount: 4},
			"empty":  {MarginText: "empty margin", ActCount: 9, WarnCount: 9},
		}, nil
	}
	return r
}

func TestListAccountSummary(t *testing.T) {
	t.Parallel()
	// covers: A3
	m := decode(t, overviewRig(t).build(t, "main"))
	accts, _ := m["accounts"].([]any)
	if len(accts) != 2 {
		t.Fatalf("accounts = %v, want main and second only", m["accounts"])
	}
	second := accts[1].(map[string]any)
	if second["alias"] != "second" || second["margin_text"] != "second margin x" || second["act_count"] != 3.0 ||
		second["warn_count"] != 4.0 || second["notices_href"] != "/options/notices" {
		t.Fatalf("second = %v", second)
	}
	if first := accts[0].(map[string]any); first["alias"] != "main" || first["act_count"] != 1.0 {
		t.Fatalf("main = %v", first)
	}
}

func TestListRowHintsOrder(t *testing.T) {
	t.Parallel()
	// covers: A4
	m := decode(t, overviewRig(t).build(t, "main"))
	decide, others := groupRows(t, m, 0), groupRows(t, m, 1)
	if got := symbols(decide); got != "AAPL,WDC" {
		t.Fatalf("decide = %s, want main first", got)
	}
	if got := symbols(others); got != "NVDA,AMD,MSFT" {
		t.Fatalf("others = %s, want by expiry", got)
	}
	aapl, wdc := decide[0], decide[1]
	if aapl["account"] != "main" || aapl["dte_text"] != "39 天" || aapl["hint_text"] != "已赚 52%，可考虑平仓" {
		t.Fatalf("aapl = %v", aapl)
	}
	if wdc["account"] != "second" || wdc["dte_text"] != "11 天" || wdc["hint_text"] != "临近到期" {
		t.Fatalf("wdc = %v", wdc)
	}
	if others[0]["hint_text"] != nil {
		t.Fatalf("nvda hint = %v, want null", others[0]["hint_text"])
	}
}

func TestListLinksAndVersion(t *testing.T) {
	t.Parallel()
	m := decode(t, overviewRig(t).build(t, "main"))
	if m["schema_version"] != 1.0 {
		t.Fatalf("schema_version = %v", m["schema_version"])
	}
	links, _ := m["links"].([]any)
	if len(links) != 3 || links[0].(map[string]any)["href"] != "/options/pnl" {
		t.Fatalf("links = %v", m["links"])
	}
}
