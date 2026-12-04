package barsrefresh

import (
	"context"
	"testing"
)

// covers: A3
func TestN225SessionDayKeepsJst(t *testing.T) {
	t.Parallel()
	book := &conBook{ids: map[string]int64{"index:N225": 14087999}}
	h := &fakeHistory{answer: fixed(mkbar("2026-11-06", "50000"))}
	st := &memBars{}
	j, err := newJob(&fixedBroker{id: 1}, h, book, st, st, nil, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), runDay, keysOf("index:N225")); res.Err != nil {
		t.Fatal(res.Err)
	}
	var days []string
	for _, call := range st.calls {
		for _, r := range call {
			days = append(days, r.SessionDay.Format(dayLayout))
		}
	}
	for _, r := range st.rows {
		days = append(days, r.SessionDay.Format(dayLayout))
	}
	if len(days) == 0 {
		t.Fatal("no row stored")
	}
	for _, d := range days {
		if d != "2026-11-06" {
			t.Fatalf("session days %v, want 2026-11-06 unchanged", days)
		}
	}
}
