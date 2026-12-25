package risk_page_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

func TestStressAndDeltaMoneyFormat(t *testing.T) {
	t.Parallel()
	// covers: A2
	c := defaultConfig()
	c.StrategyResults = fakeResults{rows: []strategyresult.Row{bookRow("main:USD", "ok", mainFacts)}}
	m, _ := build(t, c, "main")
	row := stressOf(t, m)["rows"].([]any)[0].(map[string]any)
	if got := row["worst_loss"].(map[string]any)["text"]; got != "$1,200.00" {
		t.Errorf("worst_loss text = %v", got)
	}
	if got := row["assignment_cash"].(map[string]any)["text"]; got != "$30,000.00" {
		t.Errorf("assignment_cash text = %v", got)
	}
	if got := row["move_text"]; got != "个股 −20%" {
		t.Errorf("move_text = %v", got)
	}
	lad := row["ladder"].([]any)[0].(map[string]any)
	if lad["move_text"] != "个股 −10%" || lad["pnl_text"] != "−$500.00" || lad["assignment_cash_text"] != "$10,000.00" {
		t.Errorf("ladder point = %v", lad)
	}

	dm, _ := build(t, dollarConfig(), "main")
	d := block(dm, "delta")
	cell := d["rows"].([]any)[0].(map[string]any)["delta"].(map[string]any)
	if cell["text"] != "$6,255.00；每 1% 约 $62.55" {
		t.Errorf("delta cell text = %v", cell["text"])
	}
	if tot := d["total"].(map[string]any); tot["text"] != "$6,255.00；计入 1 只，缺 0 只" {
		t.Errorf("delta total text = %v", tot["text"])
	}
}
