package optionopen

import (
	"context"
	"log/slog"
	"sort"
	"strconv"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

// codeMissingContract is the code of the reason row of an expected contract the round did not collect.
const codeMissingContract = "missing_contract"

// keyScope is the count of one key: the contracts it expected, how many it collected and the scopes of the others.
type keyScope struct {
	expected, collected int
	missing             []string // scopes, contract:<osi>, sorted
}

// scopeOf counts the expected contracts of a batch: its plan items that are not deferred by the plan, whose row the
// live band did not drop and the broker did not answer with no quote at all. A contract is collected when its row is
// ok. rows are the plan rows of the batch; osi names the contracts the pull built, by instrument id.
func scopeOf(items []contracts.OptionOpenItem, rows []contracts.OptionOpen, osi map[int]string) keyScope {
	byID := make(map[int]contracts.OptionOpen, len(rows))
	for _, r := range rows {
		byID[r.InstrumentID] = r
	}
	var sc keyScope
	for _, it := range items {
		if it.Deferred {
			continue
		}
		r, has := byID[it.InstrumentID]
		if has && (r.OutsideBand || isNoQuoteRow(r)) {
			continue
		}
		sc.expected++
		if has && r.Status == stOK {
			sc.collected++
			continue
		}
		sc.missing = append(sc.missing, missingScope(it.InstrumentID, osi))
	}
	sort.Strings(sc.missing)
	return sc
}

// missingScope is contract:<osi>; a contract the pull could not build has no osi and is named by its instrument id.
func missingScope(instrumentID int, osi map[int]string) string {
	if s, ok := osi[instrumentID]; ok {
		return "contract:" + s
	}
	return "contract:instrument-" + strconv.Itoa(instrumentID)
}

// osiByInstrument maps the instrument id of each target with a contract to its osi.
func osiByInstrument(ts []Target) map[int]string {
	out := make(map[int]string, len(ts))
	for _, t := range ts {
		if t.Problem != "" {
			continue
		}
		if s, ok := osiOf(t.Option); ok {
			out[t.Item.InstrumentID] = s
		}
	}
	return out
}

// settleKey writes the reasons of the key and returns its count.
func (p *pull) settleKey(ctx context.Context, day contracts.Day, k contracts.ExpectedKey, sc keyScope) keyScope {
	p.writeMissing(ctx, day, k, sc)
	return sc
}

// writeMissing replaces the reason rows of the key with one missing_contract row for each missing contract and logs
// the count. A writer error is logged: it never fails the run.
func (p *pull) writeMissing(ctx context.Context, day contracts.Day, k contracts.ExpectedKey, sc keyScope) {
	log := p.d.Log
	if log == nil {
		log = slog.Default()
	}
	if len(sc.missing) > 0 {
		log.Warn("option_open: contracts missing", "key", k.SubjectKey, "expected", sc.expected, "missing", len(sc.missing))
	}
	if p.d.Reasons == nil {
		return
	}
	at := p.d.Clock.Now().UTC()
	rows := make([]runview.Reason, 0, len(sc.missing))
	for _, scope := range sc.missing {
		rows = append(rows, runview.Reason{Day: day, Dataset: k.DatasetID, Subject: k.SubjectKey, Scope: scope, Code: codeMissingContract,
			Detail: scope[len("contract:"):] + ": no usable quote stored", At: at})
	}
	if err := p.d.Reasons.ReplaceReasons(ctx, day, k.DatasetID, k.SubjectKey, rows); err != nil {
		log.Warn("option_open: reasons not written", "key", k.SubjectKey, "err", err.Error())
	}
}
