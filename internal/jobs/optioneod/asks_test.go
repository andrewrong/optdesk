package optioneod

import "testing"

// A process that did not ask the key yet takes over from the stored rows of the day's capture: an answered contract is
// not asked again, a silent one once more.
func TestEodAsksTakeOverFromStoredRows(t *testing.T) {
	// covers: A7
	t.Parallel()
	r, sb := shareRig(t, "50")
	sb.shape = silentStrikes("96C", "96P")
	endsForGood(t, r.run(testDay, testKey), "TEST 18/20 (90.0%)")
	first := r.w.all()

	again, sb2 := shareRig(t, "50")
	again.job.history = storedRows(first[:20]) // the rows of the first ask
	if _, err := WithAsks(again.job, NewAsks()); err != nil {
		t.Fatal(err)
	}
	res := again.run(testDay, testKey)

	if len(sb2.calls) != 1 || len(sb2.calls[0]) != 2 || res.Usable != 20 {
		t.Fatalf("asked %v with result %+v, want the 2 silent contracts only", sb2.calls, res)
	}
}
