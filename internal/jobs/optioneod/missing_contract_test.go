package optioneod

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// missingRig runs TEST with the 4 contracts of its scope stored, one more stored contract outside the scope and one
// retired contract inside it; the quote of conid 950 (the 95 call) has no data.
func missingRig(t *testing.T) (*rig, *recordingReasons, contracts.JobResult) {
	t.Helper()
	r, rd, pairs := storedRig(t, 4, 1)
	in := fakeInstruments{conIDs: map[int64]int64{}}
	for _, ref := range rd.refs {
		expiry := string(ref.Expiry[:4] + ref.Expiry[5:7] + ref.Expiry[8:])
		in.conIDs[ref.InstrumentID] = conID(broker.Contract{Strike: ref.Strike[:len(ref.Strike)-2], Right: ref.Right, Expiry: expiry})
	}
	far := openquote.OptionRef{UnderlyingID: 1, TradingClass: "TEST", Multiplier: "100", Expiry: "2026-11-13", Strike: "200.0", Right: "P", InstrumentID: 9001}
	in.conIDs[9001] = 2000001
	retired := rd.refs[1]
	retired.Retired = true
	retired.InstrumentID = 9002
	in.conIDs[9002] = 777
	retired.Strike = "101.0"
	rd.refs = append(rd.refs, far, retired)
	if _, err := WithContracts(r.job, rd, in); err != nil {
		t.Fatal(err)
	}
	w := &recordingReasons{}
	if _, err := WithReasons(r.job, w); err != nil {
		t.Fatal(err)
	}
	r.b.status[conID(pairs[0])] = broker.StatusNoData
	return r, w, r.run(testDay, testKey)
}

func TestEodWritesMissingContractReasons(t *testing.T) {
	t.Parallel()
	// covers: A1
	_, w, res := missingRig(t)
	if res.Err != nil {
		t.Fatalf("result %+v", res)
	}
	if res.Returned != 4 || res.Usable != 3 {
		t.Fatalf("expected and collected = %d and %d, want 4 and 3 (the contract outside the scope and the retired one are not expected)", res.Returned, res.Usable)
	}
	if len(w.calls) != 1 {
		t.Fatalf("reason writes %d", len(w.calls))
	}
	var got []string
	for _, row := range w.calls[0].rows {
		if row.Code == "missing_contract" {
			got = append(got, row.Scope)
		}
	}
	if len(got) != 1 || got[0] != "contract:TEST  261106C00095000" {
		t.Fatalf("missing_contract scopes %q", got)
	}
}
