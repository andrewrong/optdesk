package option_candidates_page

import (
	"encoding/json"
	"strings"
	"testing"
)

// groupRowCount is how many rows the first (US short put) group of the v1 page lists in main and other.
func groupRowCount(t *testing.T, c Config) (int, distTiers) {
	t.Helper()
	b, err := buildV1(t.Context(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Groups []outGroup `json:"groups"`
		Tiers  *tiersView `json:"short_put_tiers"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	g := p.Groups[0]
	n := 0
	for _, tb := range []*outTable{g.Main, g.Other} {
		if tb != nil {
			n += len(tb.Rows)
		}
	}
	return n, distOf(t, p.Tiers)
}

// covers: A1
func TestHiddenPutsNotInPayload(t *testing.T) {
	t.Parallel()
	// spot 100, buy 80: strikes above 90 are hidden (95.00, 91.00).
	rows := usPuts("100", "80", "95.00", "91.00", "90.00", "85.00")
	n, d := groupRowCount(t, withRule(tierConfig(rows, fitsAll("7"))))
	if n != 2 {
		t.Errorf("group rows in the page = %d, want 2 (hidden puts stay out of the JSON)", n)
	}
	if d.PutHidden == nil || d.PutHidden.Count != 2 || !strings.Contains(d.PutHidden.Text, "2") {
		t.Errorf("put_hidden = %+v, want count 2", d.PutHidden)
	}
	if c := d.Companies[0].PutDistance; c == nil || c.Hidden != 2 {
		t.Errorf("company put_distance = %+v, want hidden 2", c)
	}
}

// TestAllPutsHiddenKeepsPage: a page whose every put is hidden still builds, with no rows.
func TestAllPutsHiddenKeepsPage(t *testing.T) {
	t.Parallel()
	rows := usPuts("100", "80", "99.00", "95.00")
	if n, _ := groupRowCount(t, withRule(tierConfig(rows, fitsAll("7")))); n != 0 {
		t.Errorf("rows = %d, want 0", n)
	}
}
