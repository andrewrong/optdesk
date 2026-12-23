package main

import "github.com/andrewrong/optdesk/internal/contracts"

// The runner asks a job for TakeRecovered, an optional method; the decorators of compute_figures forward it.

type recoveryTaker interface {
	TakeRecovered() map[contracts.Day][]contracts.ExpectedKey
}

// addRecovered appends to into what j hands out; a job without the method hands out nothing.
func addRecovered(into map[contracts.Day][]contracts.ExpectedKey, j contracts.Job) map[contracts.Day][]contracts.ExpectedKey {
	t, ok := j.(recoveryTaker)
	if !ok {
		return into
	}
	for day, keys := range t.TakeRecovered() {
		if into == nil {
			into = map[contracts.Day][]contracts.ExpectedKey{}
		}
		into[day] = append(into[day], keys...)
	}
	return into
}

// TakeRecovered is what both joined jobs recovered.
func (e easeJoined) TakeRecovered() map[contracts.Day][]contracts.ExpectedKey {
	return addRecovered(addRecovered(nil, e.scheduledJob), e.ease)
}

// TakeRecovered is what the inner jobs of the runs so far recovered.
func (l *listedJob) TakeRecovered() map[contracts.Day][]contracts.ExpectedKey {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.recovered
	l.recovered = nil
	return out
}

// keepRecovered takes what inner recovered: the next Plan may drop inner before the runner asks.
func (l *listedJob) keepRecovered(inner contracts.Job) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recovered = addRecovered(l.recovered, inner)
}
