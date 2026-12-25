package valuation_page

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

var errNoFilingReader = errors.New("valuation_page: no filing reader")

// A valuation is stale when the newest 10-Q or 10-K was filed more than staleGraceDays after its version date:
// a company announces its results a few days before it files.
const staleGraceDays = 10

// The issuer prefix of a company that files with the SEC, and the fact source of its filings.
const (
	cikPrefix = "cik:"
	secSource = "sec"
)

// staleMarks is the mark of the current version date of each entry that has one, by company key; the filing days
// are read in one call. A failed read adds the gap filings_unavailable and marks nothing.
func staleMarks(ctx context.Context, p *pageJSON, in Input, current map[string]contracts.Day) (notes map[string]string, stale int) {
	notes = map[string]string{}
	if len(current) == 0 {
		return notes, 0
	}
	filed, err := filedDays(ctx, in, slices.Sorted(maps.Keys(current)))
	if err != nil {
		p.addGap("filings_unavailable", filingsUnavailableText)
		return notes, 0
	}
	for key, version := range current {
		notes[key] = staleNote(version, filed[key])
		if strings.HasSuffix(notes[key], staleSuffix) {
			stale++
		}
	}
	return notes, stale
}

// filedDays is the newest quarterly filing day of each company key that has one, read in one call.
func filedDays(ctx context.Context, in Input, keys []string) (map[string]contracts.Day, error) {
	if in.Filings == nil {
		return nil, errNoFilingReader
	}
	issuers := map[string]string{}
	for _, r := range in.Underlying {
		if strings.HasPrefix(r.Issuer, cikPrefix) {
			issuers[r.Key] = r.Issuer
		}
	}
	var subjects []string
	for _, k := range keys {
		if s, ok := issuers[k]; ok {
			subjects = append(subjects, s)
		}
	}
	out := map[string]contracts.Day{}
	if len(subjects) == 0 {
		return out, nil
	}
	days, err := in.Filings.LatestQuarterFiled(ctx, secSource, subjects, in.Day)
	if err != nil {
		return nil, fmt.Errorf("valuation_page: filing days: %w", err)
	}
	for _, k := range keys {
		if d, ok := days[issuers[k]]; ok {
			out[k] = d
		}
	}
	return out, nil
}

// Stale reports whether a report filed on filed leaves a valuation of version date version unreviewed. A day
// that is missing or unreadable is not stale.
func Stale(version, filed contracts.Day) bool {
	v, err1 := time.Parse(time.DateOnly, string(version))
	f, err2 := time.Parse(time.DateOnly, string(filed))
	return err1 == nil && err2 == nil && f.After(v.AddDate(0, 0, staleGraceDays))
}

// staleNote is the mark of a version date given the newest filing day ("" none): a company with no quarterly
// filing is unknown, not current. "" when there is nothing to say.
func staleNote(version, filed contracts.Day) string {
	if filed == "" {
		return staleUnknownText
	}
	if !Stale(version, filed) {
		return ""
	}
	return string(filed)[len("2006-"):] + staleSuffix
}
