package quotesnapshot

import (
	"time"
)

// slotAt is the instant of the slot of day in the zone of the manifest; ok is false for a day or slot that is
// not a date or an HHMM.
func (m manifest) slotAt(day, slot string) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02 1504", day+" "+slot, m.loc)
	if err != nil || len(slot) != 4 {
		return time.Time{}, false
	}
	return t, true
}

// KeyDueAt is the slot instant of a key of day (runner.KeyDue): before it the key is held.
func (j *job) KeyDueAt(day, subjectKey string) (time.Time, bool) {
	return j.m.slotAt(day, subjectKey)
}

// SlotWindow is the window of the key of a slot of day: from the slot to the end of its grace.
func (j *job) SlotWindow(day, slot string) (from, until time.Time, ok bool) {
	at, ok := j.m.slotAt(day, slot)
	return at, at.Add(j.m.grace()), ok
}

// repeat is the distance of two starts and the span from the first slot to the last (JobRules.Every and Span).
func (m manifest) repeat() (every, span time.Duration) {
	var offs []time.Duration
	for _, s := range m.Slots {
		t, err := time.Parse("1504", s)
		if err != nil {
			continue
		}
		offs = append(offs, time.Duration(t.Hour())*time.Hour+time.Duration(t.Minute())*time.Minute)
	}
	if len(offs) < 2 {
		return 0, 0
	}
	g := time.Duration(0)
	for _, o := range offs[1:] {
		g = gcd(g, o-offs[0])
	}
	return g, offs[len(offs)-1] - offs[0]
}

func gcd(a, b time.Duration) time.Duration {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// EmptyRetryCap is the number of empty runs after which a key is recorded as empty. A run before the slot
// instant is empty and is kept missing by the reconciler, not counted.
func (j *job) EmptyRetryCap() int { return 3 }
