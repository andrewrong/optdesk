package option_candidates_page

// The size (A1) and content (A2) checks of the v2 page of R-optdesk-23, on the fixtures of bigfixture_test.go.

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// The 11-30 candidates page: 18,558,130 bytes, of which short_put_tiers "18.45 MB" (rounded to 0.01 MB, so at
// least 18,445,000 bytes). Everything else of that page is therefore at most page1130 - page1130TiersMin bytes.
const (
	page1130         = 18_558_130
	page1130TiersMin = 18_445_000
	// fullCompanies scales bigScenario to the 11-30 page: its v1 short_put_tiers is at least page1130TiersMin.
	fullCompanies = 115
	// firstScreenMax is the bound of A1: under 2 MB.
	firstScreenMax = 2_000_000
)

func tiersBytes(t *testing.T, page []byte) int {
	t.Helper()
	var top map[string]json.RawMessage
	if err := json.Unmarshal(page, &top); err != nil {
		t.Fatal(err)
	}
	return len(top["short_put_tiers"]) - overviewBytes(t, top["short_put_tiers"])
}

// overviewBytes is what the overview property takes of a tier view; the first screen does not count it
// (R-optdesk-376), TestOverviewRowSize bounds its rows instead.
func overviewBytes(t *testing.T, view []byte) int {
	t.Helper()
	var v map[string]json.RawMessage
	if err := json.Unmarshal(view, &v); err != nil {
		t.Fatal(err)
	}
	raw, ok := v["overview"]
	if !ok {
		return 0
	}
	return len(`,"overview":`) + len(raw)
}

// TestBigPageUnder2MB: the v2 page of the representative fixture, as the builder sends it, is under 2,000,000
// bytes (A1), its overview apart.
func TestBigPageUnder2MB(t *testing.T) {
	page := bigPage(t)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(page, &top); err != nil {
		t.Fatal(err)
	}
	size := len(page) - overviewBytes(t, top["short_put_tiers"])
	t.Logf("v2 page %d bytes, %d without overview (v1 %d)", len(page), size, len(bigPageV1(t)))
	if size >= firstScreenMax {
		t.Fatalf("page is %d bytes without overview, want under %d", size, firstScreenMax)
	}
}

// TestFullSizeFirstScreenUnder2MB: bigScenario scaled to the 11-30 page (its v1 short_put_tiers at least as large
// as that page's) sends short_put_tiers small enough that, with the rest of the 11-30 page, the first-screen
// response is under 2,000,000 bytes (A1). The rest is taken from the 11-30 page, not from the fixture: the fixture
// makes every tier row a stored row, so its stored table (groups) grows with the rows (about 0.4 KB a row, 2.3 MB
// here) where the 11-30 page had at most 113,130 bytes outside the tiers; that table is not short_put_tiers and
// this change leaves it as it is. The v2 tiers show exactly what the v1 tiers showed.
func TestFullSizeFirstScreenUnder2MB(t *testing.T) {
	c := bigScenarioOf(fullCompanies)
	v1, err := buildV1(t.Context(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	v2 := buildBytes2(t, c)
	t1, t2 := tiersBytes(t, v1), tiersBytes(t, v2)
	if t1 < page1130TiersMin {
		t.Fatalf("v1 short_put_tiers is %d bytes, smaller than the 11-30 page's %d", t1, page1130TiersMin)
	}
	firstScreen := t2 + page1130 - page1130TiersMin
	t.Logf("short_put_tiers v1 %d bytes, v2 %d bytes; first screen %d bytes; fixture page v1 %d, v2 %d (stored table %d)",
		t1, t2, firstScreen, len(v1), len(v2), len(v2)-t2)
	if firstScreen >= firstScreenMax {
		t.Fatalf("first screen is %d bytes, want under %d", firstScreen, firstScreenMax)
	}
	if a, b := allVisible(t, v1), allVisible(t, v2); a != b {
		t.Fatal("the full-size v2 page shows other content than its v1 page")
	}
}

// TestV2ShowsWhatV1Showed: for every scenario, the web shows the same candidates, numbers and order from the v2
// page as from the v1 page of the same view model (both tier views and the rest of the page) (A2).
func TestV2ShowsWhatV1Showed(t *testing.T) {
	t.Parallel()
	blocks, _ := blockScenario()
	jp, _ := jpConfig(t)
	jp.Names = &namesFake{names: map[int]string{21: "7203", 22: "6954", 23: "6758"}}
	jp.Tiers = markTierer()
	jp.Shortlist = &fakeShortlister{res: shortJPResult()}
	cases := map[string]Config{"big": bigScenario(), "by_company": blocks, "jp": jp}
	for _, n := range []string{"tiers_ok", "tiers_gaps"} {
		c, _ := tierScenario(n)
		cases[n] = c
	}
	cases["shortlist_ok"] = shortScenario("shortlist_ok")
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c.ScanProgress = nil // the scan bars exist in v2 only
			at := testNow
			day := buildDay
			if name == "jp" {
				at, day = jpNow, usDay
			}
			v1, err := buildV1(t.Context(), c, nil, day, at)
			if err != nil {
				t.Fatal(err)
			}
			v2, err := Build(t.Context(), c, nil, day, at)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(v1, []byte(`"short_put_tiers":{`)) && !bytes.Contains(v1, []byte(`"short_put_tiers_jpy":{`)) {
				t.Fatal("the scenario has no tier view")
			}
			a, b := allVisible(t, v1), allVisible(t, v2)
			if a == b {
				return
			}
			la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
			for i := 0; i < len(la) && i < len(lb); i++ {
				if la[i] != lb[i] {
					t.Fatalf("line %d:\n v1: %s\n v2: %s", i+1, la[i], lb[i])
				}
			}
			t.Fatalf("v1 shows %d lines, v2 %d", len(la), len(lb))
		})
	}
}
