package reconcile

import (
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// settledDays remembers, for the life of the process, the past days that were checked and left with nothing
// pending: nothing due later, no missing key to retry or close, no run going on. Such a day is not planned and
// its ledger is not used again; done is what its last check answered, for the cursor. A new reconciler (a process
// start, a job enabled or disabled) remembers nothing.
type settledDays struct {
	mu   sync.Mutex
	done map[contracts.Day]bool
	// forgot counts the forget calls of each day: a check that a backfill of its day overlaps is not remembered.
	forgot map[contracts.Day]int
	// checkedAll is the UTC date of the last full check.
	checkedAll string
}

// daily drops what is remembered on the first check of each UTC date, so that check looks at every day again.
func (s *settledDays) daily(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if date := now.UTC().Format(time.DateOnly); date != s.checkedAll {
		s.done, s.checkedAll = nil, date
	}
}

// get answers for a settled day. ok false means that the day is to be checked; token is then what put takes.
func (s *settledDays) get(day contracts.Day) (done, ok bool, token int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	done, ok = s.done[day]
	return done, ok, s.forgot[day]
}

// token is what get would answer as the token of day.
func (s *settledDays) token(day contracts.Day) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.forgot[day]
}

func (s *settledDays) put(day contracts.Day, done bool, token int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.forgot[day] != token {
		return
	}
	if s.done == nil {
		s.done = map[contracts.Day]bool{}
	}
	s.done[day] = done
}

// forget makes the next check of day a full one; a backfill of the day calls it when it ends.
func (s *settledDays) forget(day contracts.Day) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.done, day)
	if s.forgot == nil {
		s.forgot = map[contracts.Day]int{}
	}
	s.forgot[day]++
}
