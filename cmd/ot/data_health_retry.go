package main

import (
	"context"
	"net/http"
	"slices"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// The retry of the completion block of the data health page: action=retry asks for one item, action=retry_all for
// every item that can be retried. A request names its subjects and is never forced; what can be retried is judged
// here over the same block the page shows.

const (
	actionRetry    = "retry"
	actionRetryAll = "retry_all"
	// retryScope marks a request of a retry: the scheduler first reopens the given-up and confirmed-none items of it.
	retryScope = "retry"
	// retryRecent is the number of the newest requests looked through for an open one of the same item.
	retryRecent = 200
	// retryNonePath is the answer of a retry of all that had nothing to ask for.
	retryNonePath = "/" + siteDataHealthRoute + "?retry=none"
)

// postRetry serves action=retry and action=retry_all.
func postRetry(ctx context.Context, a *app, st jobrequest.Poster, clk clock.Clock, rd siteReaders, action string,
	w http.ResponseWriter, r *http.Request) {
	today, err := dayOrDefault(clk, "")
	if err != nil {
		storeFailed(a, w, "data health retry: no day")
		return
	}
	completion, err := data_health_page.CompletionOf(ctx, dataHealthInput(ctx, a, clk.Now().UTC(), today, rd))
	if err != nil || completion == nil {
		storeFailed(a, w, "data health retry: the ledger is not readable")
		return
	}
	var listed []data_health_page.OpenItem
	for _, c := range completion.Block.Categories {
		listed = append(listed, c.Open...)
	}
	var wanted []data_health_page.OpenItem
	if action == actionRetryAll {
		wanted = slices.DeleteFunc(listed, func(it data_health_page.OpenItem) bool { return !it.Retryable })
	} else {
		job, subject, day := r.PostForm.Get("job"), r.PostForm.Get("subject"), contracts.Day(r.PostForm.Get("day"))
		all := append(listed, completion.Confirmed...)
		i := slices.IndexFunc(all, func(it data_health_page.OpenItem) bool {
			return it.Job == job && it.Subject == subject && it.Day == day
		})
		switch {
		case i < 0:
			refusePage(w, data_health_page.ZhRetryHasValue, http.StatusConflict)
			return
		case !all[i].Retryable:
			refusePage(w, all[i].WhyNot, http.StatusConflict)
			return
		}
		wanted = all[i : i+1]
	}
	first, err := requestRetries(ctx, st, wanted)
	switch {
	case err != nil:
		storeFailed(a, w, "data health retry: enqueue failed")
	case first == 0:
		http.Redirect(w, r, retryNonePath, http.StatusSeeOther)
	default:
		redirectToRequest(w, r, first)
	}
}

// openRetry is the id of the open retry among recent that already runs the item, 0 when there is none.
func openRetry(recent []jobrequest.Row, it data_health_page.OpenItem) int64 {
	for _, row := range recent {
		q := row.Request
		open := (row.State == jobrequest.StateQueued || row.State == jobrequest.StateRunning) && row.WithdrawnAt.IsZero()
		if open && q.Scope == retryScope && q.JobID == it.Job && q.Day == string(it.RunDay) &&
			(len(q.Subjects) == 0 || slices.Contains(q.Subjects, it.Subject)) {
			return row.ID
		}
	}
	return 0
}

// groupRetries is one request per job and day with the subjects of the items. An item without a subject asks for the
// whole job and day, on its own.
func groupRetries(items []data_health_page.OpenItem) []jobrequest.Request {
	var out []jobrequest.Request
	for _, it := range items {
		req := jobrequest.Request{JobID: it.Job, Day: string(it.RunDay), Scope: retryScope}
		if it.Subject == "" {
			out = append(out, req)
			continue
		}
		i := slices.IndexFunc(out, func(q jobrequest.Request) bool {
			return q.JobID == req.JobID && q.Day == req.Day && len(q.Subjects) > 0
		})
		if i < 0 {
			req.Subjects = []string{it.Subject}
			out = append(out, req)
			continue
		}
		out[i].Subjects = append(out[i].Subjects, it.Subject)
		slices.Sort(out[i].Subjects)
		out[i].Subjects = slices.Compact(out[i].Subjects)
	}
	return out
}

// requestRetries queues the requests of the items that no open retry names yet. It returns the id of the first
// request that covers an item, 0 when there is none.
func requestRetries(ctx context.Context, st jobrequest.Poster, items []data_health_page.OpenItem) (first int64, err error) {
	recent, err := st.Recent(ctx, retryRecent)
	if err != nil {
		return 0, err
	}
	var wanted []data_health_page.OpenItem
	for _, it := range items {
		id := openRetry(recent, it)
		if id == 0 {
			wanted = append(wanted, it)
		} else if first == 0 {
			first = id
		}
	}
	for _, req := range groupRetries(wanted) {
		res, err := st.Enqueue(ctx, req)
		if err != nil {
			return first, err
		}
		switch res.Outcome {
		case jobrequest.EnqueueCreated, jobrequest.EnqueueExisting:
			if first == 0 {
				first = res.Row.ID
			}
		case jobrequest.EnqueueWithdrawing:
			// The open request is going away; the owner presses again when it shows withdrawn.
		case jobrequest.EnqueueBusy:
			return first, errRepairUnavailable
		}
	}
	return first, nil
}
