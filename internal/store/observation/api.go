// Package observation declares the store of raw observations and the attempt ledger of docs/design/data-completeness.md
// (Decisions 5 to 7). Collection writes one raw row per (dataset, subject, observation day, source) and judges nothing;
// the derived view of a key is complete when any source has a valid row; the ledger keeps attempts, backoff, the last
// error and evidence, and has no completion field. The types of an observation are those of package completeness.
package observation

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// Store is what collection writes to and what Gaps' callers read from.
type Store interface {
	// WriteRaw upserts the rows by (key, source): writing the same row again leaves one row, and a row with a newer
	// FetchedAt replaces the older one of the same source. A row of another source is never touched.
	WriteRaw(ctx context.Context, rows []completeness.Stored) error
	// Raw returns every row of the dataset and subject (empty subject = all) in [from, to], one per source.
	Raw(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error)
	// View returns the derived rows: one per key, the valid row of the best source when one exists.
	View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error)
}

// Attempt is the ledger row of one key: how often it was asked, when to ask next, what went wrong and the proof.
// It has no completion field: whether the key is done is the store's answer (completeness.Gaps), never the ledger's.
type Attempt struct {
	Key       completeness.Key
	Attempts  int
	NextAfter time.Time
	LastError string
	LastAt    time.Time
	Evidence  *completeness.Evidence
}

// Ledger is the attempt ledger.
type Ledger interface {
	// RecordAttempt adds one attempt of the key at when; lastError is empty for an attempt that raised none. The
	// evidence, when not nil, replaces the stored one.
	RecordAttempt(ctx context.Context, key completeness.Key, when, nextAfter time.Time, lastError string, ev *completeness.Evidence) error
	// Attempts returns the ledger rows of the dataset, sorted by subject then day.
	Attempts(ctx context.Context, dataset string) ([]Attempt, error)
}

// Validate reports a row that cannot be stored: no key, no source, no fetch time, a status without its payload.
func Validate(s completeness.Stored) error {
	switch {
	case s.Key.Dataset == "" || s.Key.Day == "":
		return errors.New("observation: key needs a dataset and a day")
	case s.Source == "":
		return fmt.Errorf("observation: %v has no source", s.Key)
	case s.FetchedAt.IsZero():
		return fmt.Errorf("observation: %v has no fetch time", s.Key)
	}
	if _, ok := s.Key.Day.Time(); !ok {
		return fmt.Errorf("observation: bad day %q", s.Key.Day)
	}
	switch s.Status {
	case completeness.StatusOK, completeness.StatusMissing:
		return nil
	case completeness.StatusSourceAbsent:
		if s.Evidence == nil || !s.Evidence.Covers(s.Key.Day) {
			return fmt.Errorf("observation: source_absent %v needs evidence that covers the day", s.Key)
		}
		return nil
	}
	return fmt.Errorf("observation: unknown status %q", s.Status)
}

// Derive folds the raw rows of one or several sources into the derived view: one row per key. A valid row wins over
// any other (the gateway is live and Flex fills in, either one completes the key); among valid rows the newest
// FetchedAt wins, ties by source name; with no valid row a source_absent row wins over missing. valid decides what a
// value is; nil means completeness.DefaultValid. The result is sorted by subject, day.
func Derive(raw []completeness.Stored, valid func(completeness.Stored) bool) []completeness.Stored {
	if valid == nil {
		valid = completeness.DefaultValid
	}
	best := make(map[completeness.Key]completeness.Stored)
	for _, r := range raw {
		cur, ok := best[r.Key]
		if !ok || better(r, cur, valid) {
			best[r.Key] = r
		}
	}
	out := make([]completeness.Stored, 0, len(best))
	for _, r := range best {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Key, out[j].Key
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Day < b.Day
	})
	return out
}

func rank(s completeness.Stored, valid func(completeness.Stored) bool) int {
	switch {
	case valid(s):
		return 2
	case s.Status == completeness.StatusSourceAbsent:
		return 1
	}
	return 0
}

func better(a, b completeness.Stored, valid func(completeness.Stored) bool) bool {
	if ra, rb := rank(a, valid), rank(b, valid); ra != rb {
		return ra > rb
	}
	if !a.FetchedAt.Equal(b.FetchedAt) {
		return a.FetchedAt.After(b.FetchedAt)
	}
	return a.Source < b.Source
}
