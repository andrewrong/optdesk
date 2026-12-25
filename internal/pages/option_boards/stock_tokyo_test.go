package option_boards

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func TestStockCardTokyoQuoteTime(t *testing.T) {
	t.Parallel()
	// covers: A5
	c := stockCfg(stockDay, stockFixture(), "AAPL")
	c.Currency = "JPY"
	c.Quotes = &fakeOpens{rows: []contracts.OptionOpen{snapshotOpen(t, 101)}}
	p, _ := buildStockPayload(t, c, stockDay)
	// received 22:39 in the owner zone (+08) is 23:39 in Tokyo
	got := cardOf(t, p, "c101").Ladder[0].Label
	if !strings.Contains(got, "东京 23:39") || strings.Contains(got, "纽约") {
		t.Errorf("bid label = %q, want the Tokyo time and no New York time", got)
	}
}
