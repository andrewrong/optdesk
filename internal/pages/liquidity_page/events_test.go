package liquidity_page

import "testing"

func TestHistoryEventsFile(t *testing.T) {
	t.Parallel()
	evs, err := loadEvents()
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, e := range evs {
		have[string(e.Day)] = true
	}
	for _, d := range []string{"2008-09-15", "2019-09-17", "2020-03-16", "2023-03-10", "2024-08-05", "2025-04-08"} {
		if !have[d] {
			t.Errorf("events.toml lacks %s", d)
		}
	}
}
