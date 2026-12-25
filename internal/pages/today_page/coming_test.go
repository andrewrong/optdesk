package today_page_test

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/today_page"
)

// covers: A1
func TestTodayComingSeparatesNote(t *testing.T) {
	t.Parallel()
	in := fullInput()
	in.Today = "2026-12-25"
	in.Coming = func(context.Context) (today_page.Coming, error) {
		return today_page.Coming{HoldsJapan: true, Events: []today_page.Event{{Day: "2027-01-22", Kind: "boj"}}}, nil
	}
	rows := build(t, in).Coming.Rows
	if len(rows) != 1 || rows[0].Text+rows[0].Note != "日本央行议息；影响日元和你的日股" {
		t.Fatalf("rows %+v", rows)
	}
}
