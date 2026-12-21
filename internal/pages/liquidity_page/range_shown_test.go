package liquidity_page

import "testing"

func TestRangeMatchesShownShare(t *testing.T) {
	t.Parallel()
	// covers: A1
	cases := []struct {
		v    float64
		kind string
	}{
		{7.96, "tight"},
		{7.94, "scarce"},
		{8.0, "tight"},
		{9.96, "ample"},
		{11.96, "transition"},
		{12.96, "abundant"},
		{12.94, "transition"},
	}
	for _, c := range cases {
		if got := rangeOf(c.v).kind; got != c.kind {
			t.Errorf("rangeOf(%v) = %s, want %s", c.v, got, c.kind)
		}
	}
}
