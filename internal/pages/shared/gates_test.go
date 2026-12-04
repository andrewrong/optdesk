package shared

import (
	"errors"
	"testing"
)

// covers: A1
func TestParseGatesShared(t *testing.T) {
	t.Parallel()
	good := `[{"gate":"quote","status":"pass","reason":""},{"gate":"events","status":"block","reason":"earnings_before_expiry"},` +
		`{"gate":"cash","status":"unknown","reason":"no_data"}]`
	gates, err := ParseGates(good)
	if err != nil || len(gates) != 3 {
		t.Fatalf("ParseGates = %v, %v", gates, err)
	}
	if gates[1] != (GateResult{Gate: "events", Status: "block", Reason: "earnings_before_expiry"}) {
		t.Errorf("gates[1] = %+v", gates[1])
	}
	if _, err := ParseGates(`[]`); err != nil {
		t.Errorf("empty array: %v", err)
	}
	bad := []string{``, `null`, `{}`, `[1]`, `[{"gate":"Q","status":"pass"}]`,
		`[{"gate":"quote","status":"weird","reason":""}]`,
		`[{"gate":"quote","status":"block","reason":""}]`,
		`[{"gate":"quote","status":"unknown","reason":"Bad Code"}]`,
		`[{"gate":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","status":"pass","reason":""}]`}
	for _, b := range bad {
		if _, err := ParseGates(b); !errors.Is(err, ErrBadGates) {
			t.Errorf("ParseGates(%q) err = %v, want ErrBadGates", b, err)
		}
	}
}
