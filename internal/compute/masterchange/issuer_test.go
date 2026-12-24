package masterchange_test

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// covers: A4
func TestIssuerMerge(t *testing.T) {
	t.Parallel()
	got := compute(t, masterchangeapi.Input{Quarters: quarters(
		one(sh("ALPHABET INC", "02079K107", 10, 1000), sh("ISHARES TR", "464287200", 10, 1000)),
		one(
			sh("ALPHABET INC", "02079K107", 10, 1000), sh("ALPHABET INC", "02079K305", 10, 1000),
			sh("ISHARES TR", "464287200", 10, 1000), sh("ISHARES TR", "464287655", 10, 1000),
		),
	)})

	q := got.Quarters[1]
	if len(q.Changes) != 3 {
		t.Fatalf("changes %+v", q.Changes)
	}
	checkChanges(t, q,
		want{"02079K", masterchangeapi.ActionAdd, "0.250000", ""},
		want{"464287200", masterchangeapi.ActionUnchanged, "0.000000", ""},
		want{"464287655", masterchangeapi.ActionNew, "0.250000", ""},
	)
	alphabet := change(t, q, "02079K")
	if !slices.Equal(alphabet.CUSIPs, []string{"02079K107", "02079K305"}) || alphabet.Weight != "0.500000" {
		t.Errorf("alphabet %+v", alphabet)
	}
}

// Every word of the list keeps the CUSIPs apart, and a word that only contains one does not.
func TestIssuerMergeFundWords(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string]int{
		"X TR": 2, "X TRUST": 2, "X ETF": 2, "X ETFS": 2, "X FD": 2, "X FDS": 2, "X FUND": 2, "X FUNDS": 2,
		"VANECK ETF-TRUST": 2, "TRANE TECHNOLOGIES": 1, "TRUSTMARK CORP": 1,
	} {
		rows := one(sh(name, "555555101", 1, 100), sh(name, "555555200", 1, 100))
		got := compute(t, masterchangeapi.Input{Quarters: quarters(rows, rows)})
		if n := len(got.Quarters[1].Changes); n != keys {
			t.Errorf("%q: %d companies, want %d", name, n, keys)
		}
	}
}
