package option_candidates_page

import "testing"

// covers: A1
func TestGroupTitlesByMarket(t *testing.T) {
	t.Parallel()
	c, _ := jpConfig(t)
	p, _ := buildJP(t, c)
	want := []string{"Short put · US", "Short put · JP", "Covered call", "Held call guard"}
	if len(p.Groups) != len(want) {
		t.Fatalf("groups = %d, want %d", len(p.Groups), len(want))
	}
	for i, w := range want {
		if got := p.Groups[i].Title; got != w {
			t.Errorf("group %d title = %q, want %q", i, got, w)
		}
	}
}
