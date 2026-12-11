package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

func TestNonTokyoWindowsNotShortened(t *testing.T) {
	// covers: A5
	t.Parallel()
	all := assembledJobs(t)
	const day = contracts.Day("2026-11-25")
	led := planOn(t, all, day)
	nyClose, _ := time.Parse(time.RFC3339, "2026-11-25T21:00:00Z")
	checked := 0
	for _, j := range nonJP(all) {
		w, ok := j.(runner.Windowed)
		if !ok {
			continue
		}
		cal, _, closeOff := w.Window()
		if cal != "" && cal != "XNYS" {
			continue
		}
		keys, _, err := j.Plan(t.Context(), day)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range keys {
			got := led.windows[k.DatasetID+"|"+string(day)].CloseAt
			if got.Before(nyClose.Add(closeOff)) {
				t.Errorf("%s %v: window close %v, earlier than the New York close %v", j.ID(), k, got, nyClose.Add(closeOff))
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no New York window checked")
	}
}
