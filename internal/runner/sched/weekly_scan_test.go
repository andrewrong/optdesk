package sched

import (
	"testing"
	"time"
)

func TestWeeklyScanDefaultsToSunday(t *testing.T) {
	t.Parallel()
	// covers: A1
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	at := func(day, hour int) time.Time { return time.Date(2026, time.November, day, hour, 0, 0, 0, ny) }
	cases := []struct {
		name string
		now  time.Time
		last time.Time
		want bool
	}{
		{"wednesday, no last scan", at(4, 10), time.Time{}, false},
		{"saturday night, no last scan", at(7, 23), time.Time{}, false},
		{"sunday morning, no last scan", at(8, 9), time.Time{}, true},
		{"sunday evening New York is monday in UTC", at(8, 21).UTC(), time.Time{}, true},
		{"sunday, scanned earlier the same day", at(8, 12), at(8, 10), false},
		{"sunday, scanned the sunday before, a minute short of a week", at(15, 9), at(8, 10), false},
		{"sunday, scanned the sunday before", at(15, 10), at(8, 10), true},
		{"monday, scan week is over but not the day", at(16, 10), at(8, 10), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := ScanDue(c.now, c.last, time.Sunday, ny); got != c.want {
				t.Fatalf("ScanDue = %v, want %v", got, c.want)
			}
		})
	}
}

func TestScanAndCatchupShareCap(t *testing.T) {
	t.Parallel()
	// covers: A2
	cases := []struct {
		name             string
		cap, used, limit int
		want             int
	}{
		{"catch-up used nothing", 40, 0, 0, 40},
		{"catch-up used 15", 40, 15, 0, 25},
		{"catch-up used the cap", 40, 40, 0, 0},
		{"catch-up over the cap", 40, 45, 0, 0},
		{"own limit below the room", 40, 10, 5, 5},
		{"own limit above the room", 40, 30, 20, 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := ScanRoom(c.cap, c.used, c.limit); got != c.want {
				t.Fatalf("ScanRoom(%d, %d, %d) = %d, want %d", c.cap, c.used, c.limit, got, c.want)
			}
		})
	}
}
