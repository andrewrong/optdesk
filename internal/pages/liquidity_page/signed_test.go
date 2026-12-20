package liquidity_page

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

// covers: A1
func TestSignedGroupsThousands(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		v    float64
		want string
	}{
		{-1234, "-1,234"},
		{1126, "+1,126"},
		{-999, "-999"},
		{999.4, "+999"},
		{0, "0"},
		{1234567, "+1,234,567"},
	} {
		if got := signed(c.v); got != c.want {
			t.Errorf("signed(%v) = %q, want %q", c.v, got, c.want)
		}
	}
}

// covers: A2
func TestWeeklyChangeMarkerGroupsThousands(t *testing.T) {
	t.Parallel()
	b := &build{in: Input{Day: "2026-12-16"}, data: map[string]compute.Series{
		"WRBWFRBL": weekly("2026-12-02", 1234),
	}}
	c := b.chartB2(window{Key: "2y", Years: 2})
	if len(c.Markers) != 1 || !strings.Contains(c.Markers[0].Text, "+1,234") {
		t.Fatalf("markers = %+v, want text with +1,234", c.Markers)
	}
}
