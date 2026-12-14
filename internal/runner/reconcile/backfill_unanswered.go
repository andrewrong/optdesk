package reconcile

import (
	"errors"
	"log/slog"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	// unansweredStop is the count of keys of one job that end retryable in a row after which a console backfill
	// runs no more keys of that job. One failed key costs 20 to 30 s, so three cost at most 90 s; one or two
	// failed keys can be the key's own, while three in a row of one job are the broker not answering.
	unansweredStop = 3
	// reasonBrokerSilent is the reason of a key not reached because its job's last keys ended retryable.
	reasonBrokerSilent = "broker_silent"
)

// unanswered counts, per job id, the keys that ended retryable in a row.
type unanswered map[string]int

// silent reports whether the job has reached the stop count.
func (u unanswered) silent(id string) bool { return u[id] >= unansweredStop }

// note reads the line of a key of the job: a ran or rerun line that ended retryable adds one, one with any other
// ending resets the count, a line of another group changes nothing. A key that ended retryable only because its
// input is missing (missing) is no sign of a silent broker: it resets the count like any other ending. So does one
// that returned rows (line.Returned > 0): the broker answered, so it is not silent. It reports
// true when this line made the job reach the stop count.
func (u unanswered) note(id string, line runner.KeyRun, missing bool) bool {
	if line.Group != runner.GroupRan && line.Group != runner.GroupRerun {
		return false
	}
	if line.ErrorCode != string(contracts.Retryable) || missing || line.Returned > 0 {
		u[id] = 0
		return false
	}
	u[id]++
	return u[id] == unansweredStop
}

// logSilent logs the stop of a job: its id, the day and the number of keys left (no ticker names).
func (r *reconciler) logSilent(id string, day contracts.Day, left int) {
	r.log.Warn("backfill stopped a job after keys ended retryable in a row",
		slog.String("job", id), slog.String("day", string(day)), slog.Int("keys_left", left))
}

// skipSilent lists k not_reached with the reason broker_silent when its job has reached the stop count; it
// runs nothing and writes nothing. It reports whether it skipped k.
func (r *reconciler) skipSilent(
	res *runner.BackfillResult, u unanswered, id string, k contracts.ExpectedKey, present map[contracts.ExpectedKey]store.PresentStatus,
) bool {
	if !u.silent(id) {
		return false
	}
	r.notReached(res, []contracts.ExpectedKey{k}, present, reasonBrokerSilent)
	fillLists(res, k, res.Keys[len(res.Keys)-1])
	return true
}

// isMissingInput reports whether err is a retryable ending marked as a missing input.
func isMissingInput(err error) bool {
	var m contracts.MissingInputError
	return errors.As(err, &m) && m.Kind() == contracts.Retryable && m.MissingInput()
}
