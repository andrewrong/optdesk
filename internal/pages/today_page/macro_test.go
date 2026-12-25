package today_page_test

import (
	"context"
	"testing"

	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/pages/today_page"
)

// covers: A2
func TestTodayMacroRules(t *testing.T) {
	t.Parallel()
	const help, hurt, flat = "help", "hurt", "flat"
	// 10-year yield 0.10 point, high-yield spread 0.25 point, VIX over 3-month above 1, state not normal.
	cases := map[string]struct {
		macro today_page.Macro
		want  map[string]string
	}{
		"at the lines": {
			today_page.Macro{
				Treasury:  &today_page.Move{Level: 4.94, Change: 4.94 - 4.84},
				HighYield: &today_page.Move{Level: 3.5, Change: -0.25},
				Vix:       &today_page.Vix{Level: 25, Ratio: 1.01},
				SP500:     &today_page.SP500{Below: -20},
				Overnight: &today_page.Overnight{Rate: 4.19, State: ls.Ample},
			},
			map[string]string{"treasury": hurt, "high_yield": help, "vix": hurt, "sp500": flat, "overnight": help},
		},
		"under the lines": {
			today_page.Macro{
				Treasury:  &today_page.Move{Level: 4.9, Change: -0.09},
				HighYield: &today_page.Move{Level: 3.5, Change: 0.24},
				Vix:       &today_page.Vix{Level: 14, Ratio: 1},
				SP500:     &today_page.SP500{Below: 0},
				Overnight: &today_page.Overnight{Rate: 4.19, State: ls.Normal},
			},
			map[string]string{"treasury": flat, "high_yield": flat, "vix": flat, "sp500": flat, "overnight": flat},
		},
		"the other way": {
			today_page.Macro{
				Treasury:  &today_page.Move{Level: 4.9, Change: -0.1},
				HighYield: &today_page.Move{Level: 3.5, Change: 0.25},
				Overnight: &today_page.Overnight{Rate: 4.19, State: ls.Tight},
			},
			map[string]string{"treasury": help, "high_yield": hurt, "vix": flat, "sp500": flat, "overnight": hurt},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := build(t, today_page.Input{Macro: func(context.Context) (today_page.Macro, error) { return c.macro, nil }})
			got := map[string]string{}
			for _, r := range v.Macro.Environment.Rows {
				got[r.Key] = r.Effect
			}
			if len(got) != 5 {
				t.Fatalf("rows %v", v.Macro.Environment.Rows)
			}
			for k, want := range c.want {
				if got[k] != want {
					t.Errorf("%s: effect %q, want %q", k, got[k], want)
				}
			}
		})
	}
}
