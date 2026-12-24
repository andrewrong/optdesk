package masterchange_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// covers: A6
func TestCodeChangeGuard(t *testing.T) {
	t.Parallel()
	other := sh("OTHER CORP", "888888101", 10, 10000)
	const exit, added = masterchangeapi.ActionExit, masterchangeapi.ActionNew
	const code = masterchangeapi.ReasonCodeChange
	tests := []struct {
		name      string
		old, next masterchangeapi.Row
		wants     []want
		activity  string
	}{
		{
			"same name but for case and punctuation, 20% apart",
			sh("OLD.CO, INC", "111111101", 100, 1000), sh("Oldco Inc", "222222101", 50, 1200),
			[]want{{"111111", exit, "0.000000", code}, {"222222", added, "0.000000", code}}, "0.000000",
		},
		{
			"a fund under the same first six characters",
			sh("ISHARES TR", "464287200", 100, 1000), sh("ISHARES TRUST", "464287655", 100, 800),
			[]want{{"464287200", exit, "0.000000", code}, {"464287655", added, "0.000000", code}}, "0.000000",
		},
		{
			"more than 20% apart",
			sh("OLDCO INC", "111111101", 100, 1000), sh("OLDCO INC", "222222101", 50, 1201),
			[]want{{"111111", exit, "-0.090909", ""}, {"222222", added, "0.107223", ""}}, "0.198132",
		},
		{
			"another company",
			sh("OLDCO INC", "111111101", 100, 1000), sh("NEWCO INC", "222222101", 50, 1000),
			[]want{{"111111", exit, "-0.090909", ""}, {"222222", added, "0.090909", ""}}, "0.181818",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := compute(t, masterchangeapi.Input{Quarters: quarters(one(other, tt.old), one(other, tt.next))})
			q := got.Quarters[1]
			checkChanges(t, q, tt.wants...)
			if q.A != tt.activity {
				t.Errorf("A %q, want %q", q.A, tt.activity)
			}
		})
	}
}

// One exit pairs with one new holding only, the one nearest in value.
func TestCodeChangePairsOnce(t *testing.T) {
	t.Parallel()
	got := compute(t, masterchangeapi.Input{Quarters: quarters(
		one(sh("OLDCO INC", "111111101", 100, 1000)),
		one(sh("OLDCO INC", "222222101", 50, 1100), sh("OLDCO INC", "333333101", 50, 1010)),
	)})
	checkChanges(t, got.Quarters[1],
		want{"222222", masterchangeapi.ActionNew, "0.521327", ""},
		want{"333333", masterchangeapi.ActionNew, "0.000000", masterchangeapi.ReasonCodeChange},
	)
}
