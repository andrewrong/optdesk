package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
)

// candidateCalendar adapts clock.Calendar to option_candidates_page.SessionCalendar.
type candidateCalendar struct{ c clock.Calendar }

// newCandidateCalendar returns the adapter; a nil calendar gives nil, so the page expects the build day.
func newCandidateCalendar(c clock.Calendar) option_candidates_page.SessionCalendar {
	if c == nil {
		return nil
	}
	return candidateCalendar{c: c}
}

// Session answers from the held calendar.
func (s candidateCalendar) Session(ctx context.Context, id string, day contracts.Day) (option_candidates_page.Session, error) {
	r, err := s.c.Session(ctx, id, day)
	if err != nil {
		return option_candidates_page.Session{}, err
	}
	return option_candidates_page.Session{IsSession: r.IsSession, OpenAt: r.OpenAt}, nil
}
