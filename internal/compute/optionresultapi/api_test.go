package optionresultapi_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optionresultapi"
)

// fakeRule answers one row that counts the positions it was given.
type fakeRule struct{}

func (fakeRule) Summarise(in optionresultapi.Input) optionresultapi.Review {
	return optionresultapi.Review{WinRate: optionresultapi.WinRate{Closed: len(in.Positions), Small: len(in.Positions) < optionresultapi.SmallSample}}
}

func TestReviewerContractFake(t *testing.T) {
	t.Parallel()
	var newRule optionresultapi.NewReviewerFunc = func() optionresultapi.Reviewer { return fakeRule{} }
	got := newRule().Summarise(optionresultapi.Input{AsOf: "2026-11-09"})
	if got.WinRate.Closed != 0 || !got.WinRate.Small {
		t.Fatalf("review = %+v", got)
	}
}
