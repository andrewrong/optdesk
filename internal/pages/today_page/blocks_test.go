package today_page_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/sectortrendapi"
	"github.com/andrewrong/optdesk/internal/pages/today_page"
)

func fullInput() today_page.Input {
	return today_page.Input{
		Macro: func(context.Context) (today_page.Macro, error) {
			return today_page.Macro{Treasury: &today_page.Move{Level: 5, Change: 0.2}}, nil
		},
		Sectors: func(context.Context) (today_page.Sectors, error) {
			return today_page.Sectors{Day: "2026-12-24", Funds: []today_page.Sector{{Name: "科技", Gap: 3.5}, {Name: "医疗", Gap: -4.7}}}, nil
		},
		Trend: func(context.Context) (sectortrendapi.Result, error) {
			return sectortrendapi.Result{
				Weeks: []sectortrendapi.Week{{From: "2026-12-18", To: "2026-12-24"}},
				Funds: []sectortrendapi.Fund{{Name: "科技", State: sectortrendapi.StateRising, Near: "2.9"}},
			}, nil
		},
		Companies: func(context.Context) ([]today_page.Company, error) {
			return []today_page.Company{{Key: "a", Name: "a", FiveDay: new(12.0)}}, nil
		},
		Account: func(context.Context) (today_page.Account, error) {
			return today_page.Account{Items: []today_page.Decision{{Act: true, Title: "item"}}}, nil
		},
		Coming: func(context.Context) (today_page.Coming, error) {
			return today_page.Coming{Events: []today_page.Event{{Day: "2027-01-08", Kind: "employment_situation"}}}, nil
		},
	}
}

// covers: A6
func TestTodayBlockFailureIsolated(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	cases := map[string]func(in *today_page.Input){
		"macro": func(in *today_page.Input) {
			in.Macro = func(context.Context) (today_page.Macro, error) { return today_page.Macro{}, boom }
		},
		"sectors": func(in *today_page.Input) {
			in.Sectors = func(context.Context) (today_page.Sectors, error) { return today_page.Sectors{}, boom }
		},
		"trend": func(in *today_page.Input) {
			in.Trend = func(context.Context) (sectortrendapi.Result, error) { return sectortrendapi.Result{}, boom }
		},
		"companies": func(in *today_page.Input) {
			in.Companies = func(context.Context) ([]today_page.Company, error) { return nil, boom }
		},
		"account": func(in *today_page.Input) {
			in.Account = func(context.Context) (today_page.Account, error) { return today_page.Account{}, boom }
		},
		"coming": func(in *today_page.Input) {
			in.Coming = func(context.Context) (today_page.Coming, error) { return today_page.Coming{}, boom }
		},
	}
	for name, fail := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := fullInput()
			fail(&in)
			v := build(t, in)
			got := map[string]bool{
				"macro": v.Macro.Environment.Reason != "", "sectors": v.Macro.Sectors.Reason != "",
				"trend": v.Macro.Trend.Reason != "", "companies": v.Company.Changes.Reason != "" && v.Company.Nearest.Reason != "",
				"account": v.Account.Reason != "", "coming": v.Coming.Reason != "",
			}
			for block, said := range got {
				if said != (block == name) {
					t.Errorf("block %s says a reason: %v", block, said)
				}
			}
			if name != "account" && len(v.Account.Items) != 1 {
				t.Errorf("the other blocks keep their content: %+v", v.Account)
			}
			if name != "sectors" && len(v.Macro.Sectors.Rows) != 2 {
				t.Errorf("sectors %+v", v.Macro.Sectors)
			}
		})
	}
}

// covers: A8
func TestTodayNothingToDo(t *testing.T) {
	t.Parallel()
	in := fullInput()
	in.Account = func(context.Context) (today_page.Account, error) {
		return today_page.Account{Cash: today_page.CashAfter{Total: 100, Text: "$100.00"}}, nil
	}
	v := build(t, in)
	if !strings.HasPrefix(v.Account.Sentence, "没有要处理的事；") || len(v.Account.Items) != 0 || v.Account.Reason != "" {
		t.Fatalf("account %+v", v.Account)
	}
}
