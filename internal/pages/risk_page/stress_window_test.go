package risk_page_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

// dayResults holds the book_risk rows and read errors of each session day.
type dayResults struct {
	rows map[contracts.Day][]strategyresult.Row
	errs map[contracts.Day]error
	// asked records the days read, in order.
	asked *[]contracts.Day
}

func (f dayResults) Results(_ context.Context, d contracts.Day, _ string) ([]strategyresult.Row, error) {
	if f.asked != nil {
		*f.asked = append(*f.asked, d)
	}
	return f.rows[d], f.errs[d]
}

// bookDay is one ok household result of session day d.
func bookDay(d contracts.Day, loss string) []strategyresult.Row {
	r := bookRow("household:USD", "ok", `{"worst_loss_USD":"`+loss+`"}`)
	r.SessionDay = d
	return []strategyresult.Row{r}
}

// stressWith is the stress block of the page of day (2026-11-10, a Tuesday) over res.
func stressWith(t *testing.T, res dayResults) map[string]any {
	t.Helper()
	c := defaultConfig()
	c.StrategyResults = res
	m, _ := build(t, c, "main")
	return stressOf(t, m)
}

// onlyStressRow is the data day and worst loss text of the one row of a stress block without a gap.
func onlyStressRow(t *testing.T, s map[string]any) (dataDay, loss any) {
	t.Helper()
	rows, _ := s["rows"].([]any)
	if s["gap"] != nil || len(rows) != 1 {
		t.Fatalf("stress = %v", s)
	}
	row, _ := rows[0].(map[string]any)
	wl, _ := row["worst_loss"].(map[string]any)
	return row["data_day"], wl["text"]
}

func TestStressUsesLatestSessionWithResults(t *testing.T) {
	// covers: A1
	t.Parallel()
	s := stressWith(t, dayResults{rows: map[contracts.Day][]strategyresult.Row{
		"2026-11-09": bookDay("2026-11-09", "900.00"),
		"2026-11-06": bookDay("2026-11-06", "600.00"),
	}})
	if d, loss := onlyStressRow(t, s); d != "2026-11-09" || !containsText(loss, "900.00") {
		t.Fatalf("row of %v with loss %v", d, loss)
	}
}

func TestStressNoResultsInWindow(t *testing.T) {
	// covers: A3
	t.Parallel()
	// 11-10, 11-09, 11-06 and 11-05 are the last 4 session days; 11-04 is the fifth.
	t.Run("older results only", func(t *testing.T) {
		s := stressWith(t, dayResults{rows: map[contracts.Day][]strategyresult.Row{
			"2026-11-04": bookDay("2026-11-04", "400.00"),
		}})
		g, _ := s["gap"].(map[string]any)
		rows, _ := s["rows"].([]any)
		if g == nil || g["reason"] != "no_data" || !containsText(g["text"], "最近 4 个交易日没有") || len(rows) != 0 {
			t.Fatalf("stress = %v", s)
		}
	})
	t.Run("fourth day counts", func(t *testing.T) {
		s := stressWith(t, dayResults{rows: map[contracts.Day][]strategyresult.Row{
			"2026-11-05": bookDay("2026-11-05", "500.00"),
		}})
		if d, _ := onlyStressRow(t, s); d != "2026-11-05" {
			t.Fatalf("data day %v", d)
		}
	})
}

func TestStressPrefersPageDay(t *testing.T) {
	t.Parallel()
	s := stressWith(t, dayResults{rows: map[contracts.Day][]strategyresult.Row{
		day:          bookDay(day, "1000.00"),
		"2026-11-09": bookDay("2026-11-09", "900.00"),
	}})
	if d, loss := onlyStressRow(t, s); d != string(day) || !containsText(loss, "1,000.00") {
		t.Fatalf("row of %v with loss %v", d, loss)
	}
}

func TestStressReadErrorStops(t *testing.T) {
	// covers: A4
	t.Parallel()
	var asked []contracts.Day
	s := stressWith(t, dayResults{asked: &asked,
		errs: map[contracts.Day]error{"2026-11-09": errors.New("db down")},
		rows: map[contracts.Day][]strategyresult.Row{"2026-11-06": bookDay("2026-11-06", "600.00")},
	})
	g, _ := s["gap"].(map[string]any)
	rows, _ := s["rows"].([]any)
	if g == nil || !containsText(g["text"], "读取 book_risk 结果失败") || len(rows) != 0 {
		t.Fatalf("stress = %v", s)
	}
	if want := []contracts.Day{day, "2026-11-09"}; !slices.Equal(asked, want) {
		t.Fatalf("read days %v, want %v", asked, want)
	}
}
