package option_boards

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/shared"
)

func TestParseGates(t *testing.T) {
	t.Parallel()
	text := `[{"gate":"quote","status":"pass","reason":""},{"gate":"events","status":"block","reason":"earnings_before_expiry"}]`
	gates, err := shared.ParseGates(text)
	if err != nil || len(gates) != 2 {
		t.Fatalf("parseGates = %v, %v", gates, err)
	}
	if s, ok := gateStatus(gates, gateEvents); !ok || s != gateBlock {
		t.Errorf("events = %q, %v", s, ok)
	}
	if s, ok := gateStatus(gates, gateQuote); !ok || s != gatePass {
		t.Errorf("quote = %q, %v", s, ok)
	}
	if _, ok := gateStatus(gates, "cash"); ok {
		t.Error("cash gate should be absent")
	}
	for _, bad := range []string{``, `null`, `{}`, `[{"gate":"Q","status":"pass"}]`,
		`[{"gate":"quote","status":"maybe"}]`, `[{"gate":"quote","status":"block","reason":"Bad Code"}]`} {
		if _, err := shared.ParseGates(bad); err == nil {
			t.Errorf("shared.ParseGates(%q) want an error", bad)
		}
	}
}
