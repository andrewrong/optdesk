package sched

import "time"

// ScanEvery is the least gap between two weekly full scans.
const ScanEvery = 7 * 24 * time.Hour

// ScanDue says whether the weekly full scan starts at now: now falls on weekday in loc, and no scan finished within
// ScanEvery before it (last is the zero time when none has, which waits for the weekday).
func ScanDue(now, last time.Time, weekday time.Weekday, loc *time.Location) bool {
	if now.In(loc).Weekday() != weekday {
		return false
	}
	return last.IsZero() || now.Sub(last) >= ScanEvery
}

// ScanRoom is how many requests the scan may dispatch in a pass whose catch-up already used `used` of the shared
// per-pass cap; limit is the scan's own limit, 0 for none beyond the cap.
func ScanRoom(perPass, used, limit int) int {
	room := max(perPass-used, 0)
	if limit > 0 {
		room = min(room, limit)
	}
	return room
}
