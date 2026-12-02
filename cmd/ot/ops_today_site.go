package main

import (
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/andrewrong/optdesk/internal/store/ops"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

// Design: docs/design/option-open-gap-jp.md#Same-morning visibility (Decision 11, entry 8).

// siteOpsTodayRoute is the retired address of the page ops_today_page: a GET answers 302 to data-health, whose
// option_open block now holds its rows.
const (
	siteOpsTodayRoute = "options/today"
	// siteOpsTodayKey is the key of the run reader that the site opener puts in siteReaders.ext.
	siteOpsTodayKey = "ops_today_runs"
)

// openRunsFunc opens the run store with a DSN (ops.OpenRuns; a test replaces it).
type openRunsFunc func(ctx context.Context, dsn string) (ops.RunStore, error)

// realOpsTodayDeps sets the real opener of the run store (the runs and reasons of a session day).
func realOpsTodayDeps(d *deps) { d.openRuns = ops.OpenRuns }

func init() {
	siteOpeners[siteOpsTodayKey] = openOpsTodayRuns
}

// readOnlyRuns hides the writer of the run store: the page reads and nothing else.
type readOnlyRuns struct{ runview.Reader }

// openOpsTodayRuns opens the run store with the pages line (the role reads the two rd views only) and gives it
// as a reader. Without an opener or the line it gives no reader and goes on: the option_open block of data-health is then absent.
func openOpsTodayRuns(ctx context.Context, a *app, track func(io.Closer, error) bool) (any, bool) {
	if a.deps.openRuns == nil {
		return nil, true
	}
	env, err := a.envFile()
	if err != nil {
		return nil, false
	}
	if env[pagesDSNName] == "" {
		return nil, true
	}
	s, err := a.deps.openRuns(ctx, env[pagesDSNName])
	if !track(s, err) {
		return nil, false
	}
	return runview.Reader(readOnlyRuns{s}), true
}

// redirectOpsToday answers a GET or HEAD of options/today with a 302 to data-health and reports whether it did.
func redirectOpsToday(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimPrefix(r.URL.Path, "/") != siteOpsTodayRoute || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	http.Redirect(w, r, "/"+siteDataHealthRoute, http.StatusFound)
	return true
}
