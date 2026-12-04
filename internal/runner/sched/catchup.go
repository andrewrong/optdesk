package sched

import "log/slog"

// CatchupPlan picks, from the missing days (oldest first), the days to dispatch now: those for which due is true, at
// most limit of them (limit <= 0 is none). left is the number of missing days not dispatched in this turn.
func CatchupPlan(days []string, due func(day string) bool, limit int) (send []string, left int) {
	for _, d := range days {
		if len(send) >= limit {
			break
		}
		if due == nil || due(d) {
			send = append(send, d)
		}
	}
	return send, len(days) - len(send)
}

// LogCatchup writes the one INFO line of a catch-up turn or weekly scan round for a dataset: the days found missing,
// the days dispatched and the days left. It also writes when all are zero.
func LogCatchup(log *slog.Logger, dataset string, missing, dispatched, left int) {
	if log == nil {
		return
	}
	log.Info("catch-up gaps", "component", "ot", "dataset", dataset, "missing_days", missing, "dispatched", dispatched, "left", left)
}
