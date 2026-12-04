//go:build pg

package main

import (
	"io"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/home_market"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// covers: A3
func TestHomeWiringReadsVolSource(t *testing.T) {
	t.Parallel()
	name := pgtest.VolDatabase(t)
	pgtest.VolBar(t, name, 1, "2026-12-03", 20.04)
	r := openVolReader(t.Context(), pgtest.ConnURL(t, name, "ot_ro_pages"), func(c io.Closer, err error) bool {
		if err == nil {
			t.Cleanup(func() { _ = c.Close() })
		}
		return err == nil
	})
	rd := siteReaders{ext: map[string]any{siteVolKey: r}}
	mc, err := homeMarketConfig(t.Context(), home_market.Config{}, rd)
	if err != nil || mc.Vol == nil {
		t.Fatalf("config %v, %v", mc.Vol, err)
	}
	pts, err := mc.Vol.VolPoints(t.Context(), "VIXCLS", "2026-12-01", "2026-12-04")
	if err != nil || len(pts) != 1 || pts[0].Source != vol.SourceIBKR {
		t.Fatalf("points %+v, %v, want one ibkr point", pts, err)
	}
}
