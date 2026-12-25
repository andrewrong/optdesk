// readlog.go writes the WARN line of a read that failed. The line never holds the text of the error, which may
// carry a connection string or a credential: only the dataset, the step (status) and the class of the error (err),
// under keys that the log handler of the program lets pass.
package data_health_page

import (
	"context"
	"errors"
	"net"
)

// The steps of the reads of the datasets block.
const (
	stepGaps     = "gaps"
	stepReader   = "reader"
	stepSessions = "sessions"
	stepCells    = "cells"
	stepNewest   = "newest_observations"
	stepFailures = "repeated_failures"

	stepCompletion = "completion"
)

// logReadFailure writes one WARN line; dataset is "" for a read of all datasets. Without a logger it does nothing.
func logReadFailure(in Input, step, dataset string, err error) {
	if in.Log == nil {
		return
	}
	in.Log.Warn("data health read failed", "component", "pages", "dataset", dataset, "status", step+"_failed", "err", errorClass(err))
}

// errorClass is timeout, canceled, the SQLSTATE of a database error, network or read_failed.
func errorClass(err error) string {
	var db interface{ SQLState() string }
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &db):
		return "sqlstate_" + db.SQLState()
	case errors.As(err, &netErr):
		return "network"
	}
	return "read_failed"
}
