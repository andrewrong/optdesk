package risk_page_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

type fakeResults struct {
	rows []strategyresult.Row
	err  error
	// asked records the strategy asked for.
	asked *string
}

func (f fakeResults) Results(_ context.Context, _ contracts.Day, strategy string) ([]strategyresult.Row, error) {
	if f.asked != nil {
		*f.asked = strategy
	}
	return f.rows, f.err
}

func bookRow(key, status, facts string) strategyresult.Row {
	return strategyresult.Row{SessionDay: day, Strategy: "book_risk", Key: key, Status: status, Facts: facts, Legs: "[]", Checks: "[]"}
}

const mainFacts = `{"worst_loss_USD":"1200.00","assignment_cash":"30000.00",` +
	`"worst_equity":"{\"move\":\"-0.20\",\"pnl\":\"-1200.00\",\"assignment_cash\":\"30000.00\"}",` +
	`"ladder_equity":"[{\"move\":\"-0.10\",\"pnl\":\"-500.00\",\"assignment_cash\":\"10000.00\"},` +
	`{\"move\":\"-0.20\",\"pnl\":\"-1200.00\",\"assignment_cash\":\"30000.00\"}]",` +
	`"equity_loss_vs_excess_liquidity":"{\"worst_loss\":\"1200.00\",\"excess_liquidity\":\"6000.00\"}"}`

func stressOf(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	s := block(m, "stress")
	if s == nil {
		t.Fatalf("no stress block in %v", m)
	}
	return s
}

func TestStressBlockRows(t *testing.T) {
	// covers: A1
	t.Parallel()
	var asked string
	c := defaultConfig()
	c.StrategyResults = fakeResults{asked: &asked, rows: []strategyresult.Row{
		bookRow("main:USD", "ok", mainFacts),
		bookRow("household:USD", "ok", `{"worst_loss_USD":"1500.00"}`),
	}}
	m, _ := build(t, c, "main")
	if asked != "book_risk" {
		t.Fatalf("asked strategy %q", asked)
	}
	s := stressOf(t, m)
	if s["gap"] != nil {
		t.Fatalf("gap %v", s["gap"])
	}
	rows, _ := s["rows"].([]any)
	if len(rows) != 2 {
		t.Fatalf("rows %v", s["rows"])
	}
	r0, _ := rows[0].(map[string]any)
	if r0["name"] != "main" || r0["data_day"] != "2026-11-10" {
		t.Fatalf("row 0 %v", r0)
	}
	wl, _ := r0["worst_loss"].(map[string]any)
	if wl["value"] != "1200.00" && wl["value"] != 1200.0 {
		t.Fatalf("worst_loss %v", wl)
	}
	if ac, _ := r0["assignment_cash"].(map[string]any); ac["text"] == "" || ac["text"] == nil {
		t.Fatalf("assignment_cash %v", r0["assignment_cash"])
	}
	if lad, _ := r0["ladder"].([]any); len(lad) != 2 {
		t.Fatalf("ladder %v", r0["ladder"])
	}
	r1, _ := rows[1].(map[string]any)
	if r1["name"] != "household" {
		t.Fatalf("row 1 %v", r1)
	}
}

func TestStressBlockGap(t *testing.T) {
	// covers: A2
	t.Parallel()
	unknown := bookRow("main:USD", "unknown", `{"unknown_reason":"no_price x2"}`)
	for name, res := range map[string]fakeResults{
		"missing": {},
		"unknown": {rows: []strategyresult.Row{unknown, bookRow("household:USD", "unknown", `{"unknown_reason":"main: no_price x2"}`)}},
		"error":   {err: errors.New("db down")},
	} {
		t.Run(name, func(t *testing.T) {
			c := defaultConfig()
			c.StrategyResults = res
			m, _ := build(t, c, "main")
			s := stressOf(t, m)
			g, _ := s["gap"].(map[string]any)
			if g == nil || g["reason"] == "" || g["text"] == "" {
				t.Fatalf("gap %v", s["gap"])
			}
			if name == "unknown" && !containsText(g["text"], "no_price x2") {
				t.Fatalf("gap text lacks the reason: %v", g)
			}
		})
	}
}

func containsText(v any, sub string) bool {
	s, _ := v.(string)
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestStressAbsentWithoutReader(t *testing.T) {
	t.Parallel()
	m, _ := build(t, defaultConfig(), "main")
	if _, ok := m["stress"]; ok {
		t.Fatal("stress present without a reader")
	}
}

const partialFacts = `{"unknown_reason":"no_vol x5; not_in_ledger x1",` +
	`"worst_equity":"{\"move\":\"-0.20\",\"pnl\":\"-900.00\",\"assignment_cash\":\"20000.00\"}",` +
	`"assignment_cash":"20000.00",` +
	`"ladder_equity":"[{\"move\":\"-0.20\",\"pnl\":\"-900.00\",\"assignment_cash\":\"20000.00\"}]",` +
	`"excluded":"[{\"underlying\":\"CPSH\",\"reason\":\"no_vol\",\"count\":1},{\"underlying\":\"GOOG\",\"reason\":\"not_in_ledger\",\"count\":1},` +
	`{\"underlying\":\"LMND\",\"reason\":\"no_vol\",\"count\":4}]"}`

func TestStressPartialAccount(t *testing.T) {
	// covers: A2
	t.Parallel()
	c := defaultConfig()
	c.StrategyResults = fakeResults{rows: []strategyresult.Row{
		bookRow("main:USD", "unknown", partialFacts),
		bookRow("household:USD", "unknown", `{"unknown_reason":"main: no_vol x5"}`),
	}}
	m, _ := build(t, c, "main")
	s := stressOf(t, m)
	if s["gap"] != nil {
		t.Fatalf("gap %v", s["gap"])
	}
	rows := s["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("rows = %v", rows)
	}
	row := rows[0].(map[string]any)
	if !containsText(row["name"], "main") || !containsText(row["name"], "部分") {
		t.Errorf("name = %v", row["name"])
	}
	if len(row["ladder"].([]any)) != 1 {
		t.Errorf("ladder = %v", row["ladder"])
	}
	for _, want := range []string{"缺波动率", "CPSH", "LMND", "不在账本", "GOOG"} {
		if !containsText(fmt.Sprint(s["notes"]), want) {
			t.Errorf("notes lack %q: %v", want, s["notes"])
		}
	}
}

func TestStressNotesNoBid(t *testing.T) {
	// covers: A6
	t.Parallel()
	c := defaultConfig()
	c.Aliases = []string{"mine", "wife"}
	withNoBid := func(noBid string) string {
		return strings.TrimSuffix(mainFacts, "}") + `,"no_bid":` + strconv.Quote(noBid) + "}"
	}
	c.StrategyResults = fakeResults{rows: []strategyresult.Row{
		bookRow("mine:USD", "ok", withNoBid(`[{"underlying":"LMND","count":1},{"underlying":"NVO","count":1}]`)),
		bookRow("wife:USD", "ok", withNoBid(`[{"underlying":"CPSH","count":2},{"underlying":"LMND","count":1}]`)),
		bookRow("household:USD", "ok", `{"worst_loss_USD":"2400.00"}`),
	}}
	m, _ := build(t, c, "mine")
	notes, _ := stressOf(t, m)["notes"].([]any)
	if want := "没有买价，按保守价计入：CPSH、LMND、NVO"; len(notes) != 1 || notes[0] != want {
		t.Fatalf("notes = %v, want %q", notes, want)
	}
}
