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

// sampledGaps are the open gaps of the captured sample, each with the key its error line names.
func sampledGaps(t *testing.T) (gaps []store.Gap, keys []contracts.ExpectedKey) {
	t.Helper()
	raw, err := os.ReadFile("testdata/open_gaps_and_recomputed_readings.txt")
	if err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile(`computefigures: (\S+) of (\S+) on`)
	for line := range strings.SplitSeq(string(raw), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 9 || f[3] != "expired" || f[6] != "NULL" {
			continue
		}
		reported, err := time.Parse("2006-01-02 15:04:05.999999-07", f[5])
		if err != nil {
			t.Fatal(err)
		}
		m := named.FindStringSubmatch(f[8])
		if m == nil {
			t.Fatalf("no key in %q", f[8])
		}
		gaps = append(gaps, store.Gap{DatasetID: f[1], Day: contracts.Day(f[2]), Reason: f[3], ReportedAt: reported,
			ErrorCode: f[7], ErrorLine: f[8]})
		keys = append(keys, contracts.ExpectedKey{DatasetID: f[1], SubjectKey: m[1] + "|market|" + m[2]})
	}
	if len(gaps) != 2 {
		t.Fatalf("%d open gaps in the sample, want 2", len(gaps))
	}
	return gaps, keys
}

// endedRetryable is a key's run that ended for a missing input and was closed at its window.
func endedRetryable(day contracts.Day, k contracts.ExpectedKey) store.Run {
	return store.Run{ID: string(day) + k.SubjectKey, Day: day, Key: k, Status: store.RunDone,
		ErrorCode: string(contracts.Retryable), ReasonCode: "expired"}
}

func TestGapClearsWhenReadingRecomputed(t *testing.T) {
	t.Parallel()
	// covers: A2
	const today = contracts.Day("2026-12-23")
	gaps, keys := sampledGaps(t)
	for i, g := range gaps {
		t.Run(string(g.Day), func(t *testing.T) {
			t.Parallel()
			r := newGapRig(utc("2026-12-23T00:30:00Z"))
			r.ops.windows[g.DatasetID] = utc("2026-12-22T21:00:00Z")
			other := contracts.ExpectedKey{DatasetID: g.DatasetID, SubjectKey: "market.rv20|underlying|NDX"}
			r.ops.runs[g.Day] = []store.Run{endedRetryable(g.Day, keys[i]), endedRetryable(g.Day, other)}
			r.ops.mark(keys[i], store.StatusPresent) // recomputed ok
			r.ops.mark(other, store.StatusNoValue)
			if err := r.led.PutGap(t.Context(), g); err != nil {
				t.Fatal(err)
			}
			// the cursor is past the day of the gap, so only today is synced
			sync := func() {
				if err := r.syn.Sync(t.Context(), today, nil); err != nil {
					t.Fatal(err)
				}
			}
			sync()
			if got := r.led.gaps(); !slices.Equal(got, []store.Gap{g}) {
				t.Fatalf("a key of the day is still missing, so the gap stays; gaps = %+v", got)
			}
			r.ops.mark(other, store.StatusPresent)
			r.clk.Advance(24 * time.Hour) // old days are rechecked once per UTC day
			sync()
			if got := r.led.gaps(); len(got) != 0 {
				t.Fatalf("every key of the day is present, so the reported gap is cleared; gaps = %+v", got)
			}
		})
	}
}

func TestRecomputeStillMissingKeepsGap(t *testing.T) {
	t.Parallel()
	gaps, keys := sampledGaps(t)
	g, k := gaps[0], keys[0]
	r := newGapRig(utc("2026-12-23T00:30:00Z"))
	r.ops.windows[g.DatasetID] = utc("2026-12-22T21:00:00Z")
	r.ops.runs[g.Day] = []store.Run{endedRetryable(g.Day, k)}
	r.ops.mark(k, store.StatusNoValue) // the recompute left the reading missing_input
	if err := r.led.PutGap(t.Context(), g); err != nil {
		t.Fatal(err)
	}
	if err := r.syn.Sync(t.Context(), "2026-12-23", nil); err != nil {
		t.Fatal(err)
	}
	if got := r.led.gaps(); !slices.Equal(got, []store.Gap{g}) {
		t.Fatalf("the gap of a key still missing stays; gaps = %+v", got)
	}
}
