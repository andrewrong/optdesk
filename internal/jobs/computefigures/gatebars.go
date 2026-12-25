package computefigures

import (
	"fmt"
	"strconv"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// barsHash is the input hash of a figure on the closes of one instrument: only the newest closes its rules can
// see (depth of them), the instrument's key and the sessions of the calendar over those closes, so a bar outside
// the window of a figure does not compute it again. lines are "day|close", oldest first; extra are the other
// input lines of the figure.
func (r *runState) barsHash(id int64, lines []string, depth int, extra []string, rules ...string) (string, bool) {
	tail := lines[max(0, len(lines)-depth):]
	from := r.day
	if len(tail) > 0 {
		from = contracts.Day(tail[0][:len(dayLayout)])
	}
	sessions, err := r.sessionLines(from)
	if err != nil {
		r.failStore(err)
		return "", false
	}
	all := append([]string{"input|" + tablePriceBar + "|" + strconv.FormatInt(id, 10) + "|" + basisTrades}, tail...)
	all = append(append(all, sessions...), extra...)
	return r.j.inputHash(all, rules...), true
}

// sessionLines are the sessions of the job's calendar from from to the day of r.
func (r *runState) sessionLines(from contracts.Day) ([]string, error) {
	days, err := r.j.stores.SessionDays.SessionDays(r.ctx, r.j.sched.calendar, from, r.day)
	if err != nil {
		return nil, fmt.Errorf("computefigures: session days: %w", err)
	}
	var out []string
	for _, d := range days {
		if d.IsSession {
			out = append(out, "session|"+string(dayOf(d.SessionDay)))
		}
	}
	return out, nil
}

// depthOf is the closes HistoricalVol sees for the widest of the rules: N returns need N+1 closes.
func (j *job) depthOf(rules ...string) int {
	n := 0
	for _, id := range rules {
		n = max(n, j.rule[id].N+1)
	}
	return n
}
