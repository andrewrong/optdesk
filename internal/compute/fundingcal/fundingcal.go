// Package fundingcal returns the funding calendar labels of a day. Pure: no I/O, no clock.
// The rules live in rules.json (versioned); business days come from the caller, whose source is
// the XNYS session calendar of the scheduler, so no holiday table is kept here.
//
// A rule names a label, the months it applies to (all when absent) and a day of month (0 is the
// last day). A date that is not a business day moves to the next business day, or to the previous
// one when the rule says roll "back" (period ends). A day within
// near_business_days business days before or after such a date also carries "near_"+label.
package fundingcal

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/fundingcalapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

//go:embed rules.json
var defaultRulesJSON []byte

const (
	dayLayout = "2006-01-02"
	maxShift  = 15 // calendar days a date may move before the source is judged empty
	maxReach  = 40 // calendar days between a day and an anchor that can still be near
)

type rule struct {
	Label  fundingcalapi.Label `json:"label"`
	Months []int               `json:"months"`
	Day    int                 `json:"day"`
	// Roll is "back" to move a date that is not a business day to the business day before it;
	// empty or "forward" moves it to the next one.
	Roll string `json:"roll"`
}

// Rules are the parsed rules file.
type Rules struct {
	Version int    `json:"version"`
	Near    int    `json:"near_business_days"`
	Rules   []rule `json:"rules"`
}

// Default returns the rules of the embedded rules.json.
func Default() (Rules, error) { return Parse(defaultRulesJSON) }

// Parse reads a rules file.
func Parse(b []byte) (Rules, error) {
	var r Rules
	if err := json.Unmarshal(b, &r); err != nil {
		return Rules{}, fmt.Errorf("parse funding calendar rules: %w", err)
	}
	if r.Version < 1 || r.Near < 0 || len(r.Rules) == 0 {
		return Rules{}, errors.New("funding calendar rules: version, near_business_days or rules invalid")
	}
	for _, x := range r.Rules {
		if x.Label == "" || x.Day < 0 || x.Day > 31 || (x.Roll != "" && x.Roll != "back" && x.Roll != "forward") {
			return Rules{}, fmt.Errorf("funding calendar rules: bad rule %+v", x)
		}
	}
	return r, nil
}

type anchor struct {
	label fundingcalapi.Label
	day   time.Time
}

// Labels returns the labels of day under rules, sorted ascending.
func Labels(r Rules, day contracts.Day, isBD fundingcalapi.IsBusinessDay) ([]fundingcalapi.Label, error) {
	d, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return nil, fmt.Errorf("funding calendar day %q: %w", day, err)
	}
	set := map[fundingcalapi.Label]bool{}
	for _, m := range []int{-1, 0, 1} {
		first := time.Date(d.Year(), d.Month()+time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		as, err := anchors(r, first, isBD)
		if err != nil {
			return nil, err
		}
		for _, a := range as {
			mark(set, a, d, r.Near, isBD)
		}
	}
	out := make([]fundingcalapi.Label, 0, len(set))
	for l := range set {
		if base, ok := strings.CutPrefix(string(l), fundingcalapi.NearPrefix); ok && set[fundingcalapi.Label(base)] {
			continue
		}
		out = append(out, l)
	}
	slices.Sort(out)
	return out, nil
}

// anchors are the shifted dates of every rule of the month starting at first.
func anchors(r Rules, first time.Time, isBD fundingcalapi.IsBusinessDay) ([]anchor, error) {
	var out []anchor
	last := first.AddDate(0, 1, -1).Day()
	for _, x := range r.Rules {
		if len(x.Months) > 0 && !slices.Contains(x.Months, int(first.Month())) {
			continue
		}
		n := min(max(x.Day, 1), last)
		if x.Day == 0 {
			n = last
		}
		t, err := shift(first.AddDate(0, 0, n-1), x.Roll == "back", isBD)
		if err != nil {
			return nil, err
		}
		out = append(out, anchor{label: x.Label, day: t})
	}
	return out, nil
}

// shift moves t to the next business day (the previous one when back), or keeps it when it is one.
func shift(t time.Time, back bool, isBD fundingcalapi.IsBusinessDay) (time.Time, error) {
	step := 1
	if back {
		step = -1
	}
	for i := 0; i <= maxShift; i++ {
		c := t.AddDate(0, 0, i*step)
		if isBD(contracts.Day(c.Format(dayLayout))) {
			return c, nil
		}
	}
	return time.Time{}, fmt.Errorf("no business day within %d days of %s", maxShift, t.Format(dayLayout))
}

// mark adds the label of a to set when d is a, and its near label when d is within n business
// days of a: the business days in (a, d] when d is after a, in [d, a) when d is before it. A near
// label is dropped by Labels when the base label is present.
func mark(set map[fundingcalapi.Label]bool, a anchor, d time.Time, n int, isBD fundingcalapi.IsBusinessDay) {
	if d.Equal(a.day) {
		set[a.label] = true
		return
	}
	lo, hi := a.day.AddDate(0, 0, 1), d
	if d.Before(a.day) {
		lo, hi = d, a.day.AddDate(0, 0, -1)
	}
	if hi.Sub(lo) > maxReach*24*time.Hour {
		return
	}
	count := 0
	for c := lo; !c.After(hi); c = c.AddDate(0, 0, 1) {
		if isBD(contracts.Day(c.Format(dayLayout))) {
			count++
		}
	}
	if count <= n {
		set[fundingcalapi.Label(fundingcalapi.NearPrefix)+a.label] = true
	}
}
