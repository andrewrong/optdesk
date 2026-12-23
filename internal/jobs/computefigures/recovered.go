package computefigures

import (
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// recoveredKeys are the keys whose missing_input reading a run made ok, until the runner takes them. Such a key may
// be of an earlier day than the run's, and no run of its own will mark it.
type recoveredKeys struct {
	mu   sync.Mutex
	days map[contracts.Day][]contracts.ExpectedKey
}

func (s *recoveredKeys) add(day contracts.Day, k contracts.ExpectedKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.days == nil {
		s.days = map[contracts.Day][]contracts.ExpectedKey{}
	}
	s.days[day] = append(s.days[day], k)
}

// TakeRecovered returns the recovered keys by day and forgets them. It is the optional method of a job that the
// runner calls after a run to mark those keys present.
func (j *job) TakeRecovered() map[contracts.Day][]contracts.ExpectedKey {
	j.recovered.mu.Lock()
	defer j.recovered.mu.Unlock()
	out := j.recovered.days
	j.recovered.days = nil
	return out
}
