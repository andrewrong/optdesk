package core

import (
	"fmt"
	"sort"
	"strings"

	"github.com/andrewrong/optdesk/internal/store"
)

const (
	maxLines = 20
	maxBytes = 3500
)

func reason(r string) string {
	switch r {
	case "expired", "crashed_repeatedly", "preflight_failed", "window_passed", "outage", "retryable":
		return r
	}
	return "unknown"
}

// noAction says whether the scheduler resolves the reason itself: the day cannot be filled any more
// (window_passed, outage) or the key is run again by itself (retryable).
func noAction(r string) bool {
	return r == "window_passed" || r == "outage" || r == "retryable"
}

func action(r string) string {
	if noAction(r) {
		return "no action needed"
	}
	return "manual action needed"
}

// line prints the gap with a non-empty reason (the stored one, else the error line, else "reason
// unknown") and whether the owner has to act.
func line(g store.Gap) string {
	var t string
	switch {
	case g.Reason == "preflight_failed":
		t = fmt.Sprintf("job %s day %s %s", g.JobID, g.Day, reason(g.Reason))
	case g.Reason == "" && g.ErrorLine == "":
		t = fmt.Sprintf("dataset %s day %s reason unknown", g.DatasetID, g.Day)
	default:
		t = fmt.Sprintf("dataset %s day %s %s", g.DatasetID, g.Day, reason(g.Reason))
	}
	if g.ErrorLine != "" && g.Reason != "preflight_failed" {
		t += ": " + g.ErrorLine // stored redacted and cut by the runner (R-optdesk-190)
	}
	return t + " (" + action(g.Reason) + ")"
}

func sortGaps(gaps []store.Gap) {
	sort.SliceStable(gaps, func(i, j int) bool {
		a, b := gaps[i], gaps[j]
		if !a.FirstSeenAt.Equal(b.FirstSeenAt) {
			return a.FirstSeenAt.Before(b.FirstSeenAt)
		}
		if a.JobID != b.JobID {
			return a.JobID < b.JobID
		}
		return a.DatasetID < b.DatasetID
	})
}

// buildText is a pure function of the gaps: it sorts a copy, prints at most 20 gap lines and
// stays under 3500 bytes, and returns the text with the gaps printed in it.
func buildText(gaps []store.Gap) (string, []store.Gap) {
	s := append([]store.Gap(nil), gaps...)
	sortGaps(s)
	n := min(len(s), maxLines)
	for ; n > 1; n-- {
		if t := render(s, n); len(t) <= maxBytes {
			return t, s[:n]
		}
	}
	return render(s, n), s[:n]
}

func render(s []store.Gap, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "optdesk: %d job(s) missed work", len(s))
	for _, g := range s[:n] {
		b.WriteString("\n")
		b.WriteString(line(g))
	}
	if m := len(s) - n; m > 0 {
		fmt.Fprintf(&b, "\nand %d more", m)
	}
	return b.String()
}
