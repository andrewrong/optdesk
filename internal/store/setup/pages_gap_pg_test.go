//go:build pg

package setup

import (
	"net/url"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/gapviewstore"
)

// asRoleDSN returns dsn with every session of the connection set to role, so a store opened on it runs as that role.
func asRoleDSN(t *testing.T, dsn, role string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("options", "-c role="+role)
	u.RawQuery = q.Encode()
	return u.String()
}

// covers: A1
func TestPagesRoleReadsSeriesPointGaps(t *testing.T) {
	t.Parallel()
	ctx, c, dsn := presenceDB(t)
	seedRows(ctx, t, c)
	execAll(ctx, t, c, `INSERT INTO ops.observation_raw (dataset, subject, obs_day, source, fetched_at, status, ev_source, ev_from, ev_to)
		VALUES ('obs.series_point', 'DGS2', '2026-11-02', 'fred', now(), 'source_absent', 'fred', '2026-11-02', '2026-11-02')`)
	st := openObservation(ctx, t, asRoleDSN(t, dsn, roleRoPages))
	res, ok, err := gapviewstore.Reader{Contracts: presenceContracts(), Store: st}.Dataset(ctx, "obs.series_point", presenceDay, presenceDay)
	if err != nil || !ok {
		t.Fatalf("gaps as ot_ro_pages = %v, %v; want an answer", ok, err)
	}
	var absent bool
	for _, g := range res.Gaps {
		if g.Key.Subject == "DGS10" {
			t.Errorf("gap %+v: DGS10 has a row", g)
		}
		if g.Key.Subject == "DGS2" && g.Evidence != nil {
			absent = true
		}
	}
	if !absent {
		t.Errorf("gaps %+v: want DGS2 listed with its source_absent evidence, read through the rd view", res.Gaps)
	}
}
