package optionopen

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// recapturer is what a manual re-capture needs of the pull job: the symbol asked again and the symbols that came
// back with a usable row.
type recapturer interface {
	Recapture(ctx context.Context, day contracts.Day, symbol string) (contracts.JobResult, []string)
}

// covers: A1
func TestRecaptureScopedToUnderlying(t *testing.T) {
	t.Parallel()
	s := seed(2, 3)
	// Both stocks already have final rows: a re-capture asks again all the same.
	for _, it := range s.items {
		_ = s.InsertOptionOpen(context.Background(), []contracts.OptionOpen{storedRow(sessDay, "0945", it.InstrumentID, stOK)})
	}
	b := newFake(100)
	rc, ok := newPull(t, s, b).(recapturer)
	if !ok {
		t.Fatal("the pull job has no Recapture")
	}
	res, fresh := rc.Recapture(context.Background(), pullDay, "S1")
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if got := asked(b); got != 3 {
		t.Errorf("asked %d option contracts, want the 3 planned for S1", got)
	}
	for _, c := range b.optCalls[0] {
		if c.ConID < 10000 || c.ConID > 10020 {
			t.Errorf("asked con id %d, which is not an S1 contract", c.ConID)
		}
	}
	if len(fresh) != 1 || fresh[0] != "S1" {
		t.Errorf("fresh %v, want [S1]", fresh)
	}
}
