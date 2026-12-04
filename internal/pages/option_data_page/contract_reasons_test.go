package option_data_page

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

func TestDataPageShowsNoConIDAndMissingContract(t *testing.T) {
	t.Parallel()
	// covers: A6
	f := &fakeReasons{byDay: map[contracts.Day][]runview.Reason{"2026-11-06": {
		reason("no_con_id", "AAPL", "AAPL  261218P00090000: instrument not bound"),
		reason("missing_contract", "AAPL", "AAPL  261218P00095000: no usable quote stored"),
		reason("missing_contract", "MSFT", "other symbol"),
		reason("no_chain", "AAPL", "other code"),
	}}}
	got, err := reasonNotes(t.Context(), Config{Symbol: "AAPL", Reasons: f}, "2026-11-06")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"AAPL  261218P00090000: instrument not bound", "AAPL  261218P00095000: no usable quote stored"}
	if !slices.Equal(got, want) {
		t.Fatalf("notes = %q, want %q", got, want)
	}
}
