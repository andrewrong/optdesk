package liquidity_page

import "testing"

// covers: A1
func TestIndicatorNameOfNotesInCirculation(t *testing.T) {
	t.Parallel()
	_, rows := buildIndicators(t, fixtureReader())
	r, ok := byCode(rows, "WLFN")
	if !ok {
		t.Fatal("no WLFN row")
	}
	if r.Name != "流通现金（联邦储备券）" {
		t.Errorf("WLFN name = %q, want 流通现金（联邦储备券）", r.Name)
	}
}
