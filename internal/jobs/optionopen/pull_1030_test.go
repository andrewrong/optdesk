package optionopen

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts/gen"
)

func TestPullBatchesHeldUnderlyingsFirst(t *testing.T) {
	// covers: A1
	t.Parallel()
	s := seed(4, 2)
	for i := range s.items {
		if s.items[i].UnderlyingID != 3 {
			s.items[i].Class = gen.OptionOpenItemClassPuts
		}
	}
	p := newPull(t, s, newFake(100)).(*pull)
	p.m.MaxPerKey = 2 // one stock per batch
	bs := p.cutBatches(s.items)
	var order []int
	for _, b := range bs {
		order = append(order, b.items[0].UnderlyingID)
	}
	want := []int{3, 1, 2, 4}
	if len(order) != len(want) {
		t.Fatalf("underlyings by batch %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("underlyings by batch %v, want %v", order, want)
		}
	}
	if bs[0].subject != "batch-001" || bs[3].subject != "batch-004" {
		t.Errorf("subjects %q..%q stay positional", bs[0].subject, bs[3].subject)
	}
}

func usUntil(t *testing.T) time.Time {
	t.Helper()
	b := newFake(100)
	j, ok := newPull(t, seed(1, 1), b).(liveJob)
	if !ok {
		t.Fatal("option_open is not a live job")
	}
	until, known := j.LiveUntil("2026-11-06", "batch-001")
	if !known {
		t.Fatal("no live deadline")
	}
	return until
}

func TestUSPullStartsBatchUntil1030(t *testing.T) {
	// covers: A2
	t.Parallel()
	until := usUntil(t)
	at := time.Date(2026, 11, 6, 15, 29, 0, 0, time.UTC) // 10:29 ET, after the old 10:00 stop
	if at.After(until) {
		t.Fatalf("a batch at 10:29 ET is past the deadline %v", until)
	}
}

func TestUSPullStopsAfter1030(t *testing.T) {
	// covers: A3
	t.Parallel()
	until := usUntil(t)
	if !until.Equal(time.Date(2026, 11, 6, 15, 30, 0, 0, time.UTC)) {
		t.Fatalf("deadline %v, want 10:30 ET", until)
	}
	if !time.Date(2026, 11, 6, 15, 31, 0, 0, time.UTC).After(until) {
		t.Fatal("10:31 ET is not past the deadline")
	}
}
