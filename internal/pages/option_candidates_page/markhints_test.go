package option_candidates_page

import (
	"strings"
	"testing"
)

func TestMarksCellShowsOpenSourceHints(t *testing.T) {
	t.Parallel()
	c := cand("short_put", 1, "ok")
	c.Marks = `["eod_fallback","oi_prior_session"]`
	cell := marksCell(c).(valueCell)
	if len(cell.Badges) != 2 {
		t.Fatalf("badges = %v", cell.Badges)
	}
	for i, hint := range []string{
		"数据来源：收盘",
		"Open interest is from an earlier session",
	} {
		if !strings.Contains(cell.Badges[i], hint) {
			t.Errorf("badge %d = %q, want hint %q", i, cell.Badges[i], hint)
		}
	}
}

func TestMarksCellUnknownMarkStillAsStored(t *testing.T) {
	t.Parallel()
	c := cand("short_put", 1, "ok")
	c.Marks = `["some_future_mark"]`
	cell := marksCell(c).(valueCell)
	if len(cell.Badges) != 1 || cell.Badges[0] != "some_future_mark" {
		t.Errorf("badges = %v", cell.Badges)
	}
}

func TestMarksCellHidesSourceMarks(t *testing.T) {
	t.Parallel()
	c := cand("short_put", 1, "ok")
	c.Marks = `["buy_from_valuation"]`
	if cell := marksCell(c).(valueCell); len(cell.Badges) != 0 || cell.Text != dash {
		t.Errorf("valuation only: %+v", cell)
	}
	c.Marks = `["buy_from_hand"]`
	if cell := marksCell(c).(valueCell); len(cell.Badges) != 0 || cell.Text != dash {
		t.Errorf("hand only: %+v", cell)
	}
	c.Marks = `["buy_from_valuation","eod_fallback","some_future_mark","buy_from_hand"]`
	cell := marksCell(c).(valueCell)
	if len(cell.Badges) != 2 || !strings.HasPrefix(cell.Badges[0], "数据来源：收盘") || cell.Badges[1] != "some_future_mark" {
		t.Errorf("mixed: %v", cell.Badges)
	}
}

func TestMarksCellChainDay(t *testing.T) {
	t.Parallel()
	c := cand("short_put", 1, "ok")
	c.Marks = `["eod_fallback","chain_day:2026-11-06","spot_quote:2026-11-06"]`
	cell := marksCell(c).(valueCell)
	if len(cell.Badges) != 1 || cell.Badges[0] != "数据来源：收盘 11-06（开盘没有采到可用报价，已用前一日收盘链）" {
		t.Errorf("badges = %v", cell.Badges)
	}
	c.Marks = `["spot_quote:2026-11-06","spot_chain"]`
	c.SessionDay = "2026-11-09"
	cell = marksCell(c).(valueCell)
	if len(cell.Badges) != 1 || cell.Badges[0] != "数据来源：开盘 11-09" {
		t.Errorf("spot marks: %+v", cell)
	}
}

func TestChainSourceNoteSeparatesCapture(t *testing.T) {
	t.Parallel()
	c := cand("short_put", 1, "ok")
	c.Marks = `["eod_fallback","chain_day:2026-11-06","above_buy_price"]`
	cell := marksCell(c).(valueCell)
	if len(cell.Badges) != 2 {
		t.Fatalf("badges = %v", cell.Badges)
	}
	if !strings.HasPrefix(cell.Badges[0], "数据来源：收盘 11-06") || !strings.Contains(cell.Badges[0], "开盘没有采到可用报价") {
		t.Errorf("source note = %q", cell.Badges[0])
	}
	if strings.Contains(cell.Badges[1], "数据来源") || !strings.HasPrefix(cell.Badges[1], "above_buy_price") {
		t.Errorf("screening mark = %q", cell.Badges[1])
	}
	c.Marks = `["strong_buy"]`
	c.SessionDay = "2026-11-09"
	cell = marksCell(c).(valueCell)
	if len(cell.Badges) != 2 || cell.Badges[0] != "数据来源：开盘 11-09" || !strings.HasPrefix(cell.Badges[1], "strong_buy") {
		t.Errorf("open: %v", cell.Badges)
	}
}
