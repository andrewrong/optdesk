//go:build pg

package optioneod

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/snapshot"
)

// covers: A3
func TestOptionEodUnderlyingEventTsRoundTripPg(t *testing.T) {
	t.Parallel()
	r := newRig(t, "2026-11-06 17:00")
	snapTs := tsAt(20, 59)
	r.job.b = &tsBroker{fakeBroker: r.b, snap: broker.Quote{Last: new(float64(101)), EventTs: snapTs}, optTs: tsAt(21, 30)}
	if res := r.run(testDay, testKey); res.Err != nil || res.Returned == 0 {
		t.Fatalf("result %+v", res)
	}
	rows := r.w.all()
	var ids []int64
	for _, row := range rows {
		ids = append(ids, int64(row.InstrumentID), int64(row.UnderlyingID))
	}
	name := bracketDatabase(t, ids)
	ctx := context.Background()
	w, err := snapshot.OpenOptionEod(ctx, pgtest.ConnURL(t, name, "ot_w_option_eod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.InsertOptionEod(ctx, rows); err != nil {
		t.Fatal(err)
	}
	rd, err := snapshot.OpenOptionEod(ctx, pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := rd.OptionEod(ctx, int64(rows[0].UnderlyingID), "2000-01-01", "2100-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no rows read back")
	}
	for _, g := range got {
		if g.UnderlyingEventTs == nil || !g.UnderlyingEventTs.Equal(*snapTs) {
			t.Fatalf("instrument %d underlying_event_ts %v, want %v", g.InstrumentID, g.UnderlyingEventTs, snapTs)
		}
	}
}
