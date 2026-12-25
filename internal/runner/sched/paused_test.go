package sched

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

const pausedReason = "broker is not reachable"

// leftOutAtStart is the jobs and reasons of the "job left out" lines of the captured log of a start without IBKR.
func leftOutAtStart(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("testdata/broker_down_start.txt")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`msg="job left out" component=ot job=(\S+) status="([^"]+)"`).FindAllStringSubmatch(string(b), -1) {
		out[m[1]] = m[2]
	}
	if len(out) == 0 {
		t.Fatal("no left-out line in the sample")
	}
	return out
}

func TestBrokerDownAtStartWritesNoJobGap(t *testing.T) {
	t.Parallel()
	// covers: A1
	r := newGapRig(tickerStart)
	WithPausedReason(r.syn, pausedReason)
	disabled := leftOutAtStart(t)
	disabled["fred_series"] = "FRED_API_KEY is not set"
	r.sync(t, disabled)
	want := []store.Gap{{JobID: "fred_series", Day: gapDay, Reason: "preflight_failed"}}
	if got := r.led.gaps(); !slices.Equal(got, want) {
		t.Fatalf("gaps = %+v, want only the gap of the job without a key", got)
	}
}

// falseGaps is the captured rows of ops.job_gap, all open, as they were right after the false alarm.
func falseGaps(t *testing.T) []store.Gap {
	t.Helper()
	b, err := os.ReadFile("testdata/preflight_false_gaps.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out []store.Gap
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n")[1:] {
		f := strings.Split(line, "\t")
		out = append(out, store.Gap{JobID: f[0], DatasetID: f[1], Day: contracts.Day(f[2]), Reason: f[3]})
	}
	return out
}

func TestRecoveredJobClearsPreflightGapsOfAllDays(t *testing.T) {
	t.Parallel()
	// covers: A4
	r := newGapRig(tickerStart)
	r.led.open = falseGaps(t)
	// bars_refresh is still out: its gaps stay; the other jobs are back.
	r.sync(t, map[string]string{"bars_refresh": "the job could not be built"})
	got := r.led.gaps()
	want := slices.DeleteFunc(falseGaps(t), func(g store.Gap) bool { return g.JobID != "bars_refresh" })
	if !slices.Equal(got, want) {
		t.Fatalf("open gaps = %+v, want only those of bars_refresh", got)
	}
}

// A start with the cursor caught up walks no day, so no Sync is called: the gaps are cleared all the same.
func TestRecoveredJobClearsPreflightGapsOfAllDaysWhenNothingToWalk(t *testing.T) {
	t.Parallel()
	// covers: A4
	h := newHarness(t)
	h.ops.cursor = "2025-11-26"
	led := &gapLedger{open: falseGaps(t)}
	syn := NewGapSyncer(newGapOps(), led, h.clk)
	h.gaps = syn
	h.run()
	h.until("reconcile:2025-11-26")
	h.settle()
	if got := led.gaps(); len(got) != 0 {
		t.Fatalf("open gaps = %+v, want none", got)
	}
}

func TestDisabledJobGapWrittenOnceForToday(t *testing.T) {
	t.Parallel()
	// covers: A5
	r := newGapRig(tickerStart)
	noKey := map[string]string{"fred_series": "FRED_API_KEY is not set"}
	// The ticker walks past days first, then today; a later check does the same.
	for range 2 {
		for _, day := range []contracts.Day{"2025-11-24", "2025-11-25", "2025-11-26"} {
			if err := r.syn.Sync(t.Context(), day, noKey); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := []store.Gap{{JobID: "fred_series", Day: "2025-11-26", Reason: "preflight_failed"}}
	if got := r.led.gaps(); !slices.Equal(got, want) {
		t.Fatalf("gaps = %+v, want one of today", got)
	}
	// The next day the job is still out: the open record stands.
	r.clk.Advance(24 * time.Hour)
	if err := r.syn.Sync(t.Context(), "2025-11-27", noKey); err != nil {
		t.Fatal(err)
	}
	if got := r.led.gaps(); !slices.Equal(got, want) {
		t.Fatalf("gaps = %+v, want the one record", got)
	}
}

// The gaps of data (dataset and day) are written and cleared as before while jobs are paused for the broker.
func TestKeyGapsUnchangedByBrokerOutage(t *testing.T) {
	t.Parallel()
	r := newGapRig(tickerStart)
	WithPausedReason(r.syn, pausedReason)
	r.addRun(retryRun)
	paused := map[string]string{"quote_snapshot": pausedReason}
	r.sync(t, paused)
	r.wantGap(t, "expired")
	r.ops.mark(gapKey, store.StatusPresent)
	r.sync(t, paused)
	r.wantGap(t, "")
}
