package shared

import "testing"

func TestSourceRanksOrderFollowsConfig(t *testing.T) {
	t.Parallel()
	def, err := DefaultSourceRanks()
	if err != nil {
		t.Fatal(err)
	}
	swapped, err := ParseSourceRanks([]byte("[rank]\nfx_rate = [\"fred_h10\", \"ibkr_midpoint\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := def.Order("fx_rate"); len(got) != 2 || got[0] != "ibkr_midpoint" {
		t.Errorf("default order = %v", got)
	}
	if got := swapped.Order("fx_rate"); len(got) != 2 || got[0] != "fred_h10" {
		t.Errorf("swapped order = %v", got)
	}
	if got := swapped.Order("nope"); got != nil {
		t.Errorf("unknown dataset = %v", got)
	}
}

func TestParseSourceRanksRejectsRepeat(t *testing.T) {
	t.Parallel()
	if _, err := ParseSourceRanks([]byte("[rank]\nx = [\"a\", \"a\"]\n")); err == nil {
		t.Fatal("want error")
	}
}
