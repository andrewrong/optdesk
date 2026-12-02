package computefigures

import (
	"fmt"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func sessionsFrom(start string, n int) []contracts.Day {
	t, _ := time.Parse("2006-01-02", start)
	var out []contracts.Day
	for i := range n {
		out = append(out, contracts.Day(t.AddDate(0, 0, i).Format("2006-01-02")))
	}
	return out
}

func TestFingerprintInvalidate(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sess := sessionsFrom("2026-01-01", 60)
	in := InputObs{Key: "bars|1", Day: sess[10], Value: "100", UpdatedAt: base}
	cases := []struct {
		name string
		next InputObs
		want bool
	}{
		{"same", in, false},
		{"value", InputObs{Key: in.Key, Day: in.Day, Value: "101", UpdatedAt: base}, true},
		{"updated_at", InputObs{Key: in.Key, Day: in.Day, Value: "100", UpdatedAt: base.Add(time.Hour)}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := NewInvalidator(time.Minute, Rv20Affected("market.rv20", sess))
			if !v.Observe(in, base) {
				t.Fatal("first sight must mark dirty")
			}
			if got := v.Observe(c.next, base); got != c.want {
				t.Fatalf("Observe = %v, want %v", got, c.want)
			}
		})
	}
}

func TestAffectedRangeOnly(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	sess := sessionsFrom("2026-01-01", 60)
	v := NewInvalidator(time.Minute, Rv20Affected("market.rv20", sess))
	v.Observe(InputObs{Key: "bars|1", Day: sess[10], Value: "1", UpdatedAt: base}, base)
	if v.Dirty() != 20 {
		t.Fatalf("dirty = %d, want 20", v.Dirty())
	}
	out, r := v.Drain(base.Add(2 * time.Minute))
	if len(out) != 20 || r.From != sess[10] || r.To != sess[29] {
		t.Fatalf("got %d outputs, range %v", len(out), r)
	}
}

func TestDebounceDedupe(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	sess := sessionsFrom("2026-01-01", 60)
	v := NewInvalidator(time.Minute, Rv20Affected("market.rv20", sess))
	v.Observe(InputObs{Key: "bars|1", Day: sess[10], Value: "1"}, base)
	v.Observe(InputObs{Key: "bars|1", Day: sess[11], Value: "2"}, base.Add(30*time.Second))
	if out, _ := v.Drain(base.Add(40 * time.Second)); len(out) != 0 {
		t.Fatalf("released %d inside the quiet time", len(out))
	}
	out, r := v.Drain(base.Add(2 * time.Minute))
	if len(out) != 21 || r.To != sess[30] {
		t.Fatalf("got %d outputs to %v, want 21 distinct to %s", len(out), r.To, sess[30])
	}
	seen := map[string]bool{}
	for _, k := range out {
		id := fmt.Sprint(k)
		if seen[id] {
			t.Fatalf("duplicate %s", id)
		}
		seen[id] = true
	}
	if v.Dirty() != 0 {
		t.Fatal("drained outputs must leave the set")
	}
}

func TestNotBeforeInputTime(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	v := NewInvalidator(0, func(in InputObs) []OutputKey { return []OutputKey{{Key: "k", Day: "2026-01-05"}} })
	v.Observe(InputObs{Key: "x", Day: "2026-01-05", Value: "1"}, now)
	if out, _ := v.Drain(now); len(out) != 0 {
		t.Fatal("ran before the input's day")
	}
	if out, _ := v.Drain(now.AddDate(0, 0, 5)); len(out) != 1 {
		t.Fatal("not released once the day came")
	}
	if ShouldWriteMissing(false) {
		t.Fatal("incomplete input must not write a missing row")
	}
}

func TestNotAfterIsLatestMarkedDay(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	v := NewInvalidator(0, func(in InputObs) []OutputKey { return []OutputKey{{Key: "k", Day: "2026-01-20"}} })
	v.Observe(InputObs{Key: "x", Day: "2026-01-10", Value: "1"}, now)
	v.Observe(InputObs{Key: "y", Day: "2026-01-05", Value: "1"}, now)
	if out, _ := v.Drain(now.AddDate(0, 0, 6)); len(out) != 0 {
		t.Fatal("released before the later input's day")
	}
	if out, _ := v.Drain(now.AddDate(0, 0, 10)); len(out) != 1 {
		t.Fatal("not released after it")
	}
}
