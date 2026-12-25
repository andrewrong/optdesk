package computefigures

import (
	"strconv"
	"sync"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// rvDirty keeps, per index instrument, the Invalidator that watches its bars. The state lives as long as the job;
// after a restart every bar is seen anew and the affected outputs are recomputed once (store skips equal rows).
type rvDirty struct {
	mu   sync.Mutex
	invs map[int64]*rvWatch
}

type rvWatch struct {
	inv      *Invalidator
	sessions []contracts.Day
}

// watch is the watcher of the instrument; the caller holds d.mu.
func (d *rvDirty) watch(id int64, outKey string) *rvWatch {
	if d.invs == nil {
		d.invs = map[int64]*rvWatch{}
	}
	w := d.invs[id]
	if w == nil {
		w = &rvWatch{}
		w.inv = NewInvalidator(0, func(in InputObs) []OutputKey { return Rv20Affected(outKey, w.sessions)(in) })
		d.invs[id] = w
	}
	return w
}

// dirtyOutputs observes the bars of the instrument and drains the outputs they made dirty and that may run now.
func (r *runState) dirtyOutputs(t target, rows []contracts.PriceBar) []OutputKey {
	d := r.j.rv
	d.mu.Lock()
	defer d.mu.Unlock()
	w := d.watch(t.subj.id, t.rule.ID)
	w.sessions = w.sessions[:0]
	for _, row := range rows {
		w.sessions = append(w.sessions, dayOf(row.SessionDay))
	}
	for _, row := range rows {
		w.inv.Observe(InputObs{Key: "bars|" + strconv.FormatInt(t.subj.id, 10), Day: dayOf(row.SessionDay),
			Value: row.Close, UpdatedAt: row.ReceivedAt}, r.j.clk.Now())
	}
	out, _ := w.inv.Drain(r.j.clk.Now())
	return out
}

// recomputeAffected recomputes the RV20 of the sessions before the as-of day whose window holds a bar that is new
// or changed, and of no other. The as-of day itself is computed by the caller. A session whose window is not yet
// full has inputs that are not complete, so no missing row is written for it.
func (r *runState) recomputeAffected(t target, rows []contracts.PriceBar, closes compute.Series) {
	for _, k := range r.dirtyOutputs(t, rows) {
		if k.Day >= r.day {
			continue
		}
		n := 0
		for n < len(closes) && closes[n].Day <= k.Day {
			n++
		}
		if !ShouldWriteMissing(n > t.rule.N) {
			continue
		}
		sub := &runState{j: r.j, ctx: r.ctx, day: k.Day}
		got := map[string]held{}
		sub.haveBars(got, t.subj.name, closes[n-1].Day, k.Day)
		t.needs = sub.needs(t, got)
		hash, ok := sub.barsHash(t.subj.id, lineOf(closes[:n], rows), r.j.depthOf(t.rule.ID), nil, t.rule.ID)
		if !ok || sub.unchanged(t, hash) {
			if sub.firstErr != nil {
				r.catchupFail(sub.firstErr)
			}
			continue
		}
		f := r.j.figs.HistoricalVol(t.rule.ID, closes[:n], k.Day)
		in := []input{{table: tablePriceBar, keys: []string{strconv.FormatInt(t.subj.id, 10) + "|" + basisTrades}}}
		sub.store(t, f, hash, in, hvParams(t.rule))
		if sub.firstErr != nil {
			r.catchupFail(sub.firstErr)
		}
	}
}

// lineOf is the rows_sha256 lines of the closes up to the last of c, as runHv30 writes them.
func lineOf(c compute.Series, rows []contracts.PriceBar) []string {
	lines := make([]string, 0, len(c))
	for i := range c {
		lines = append(lines, string(c[i].Day)+"|"+rows[i].Close)
	}
	return lines
}
