package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The owner's retry of the completion block (data_health_retry.go) asks for items by name. Those that were given up or
// confirmed without data are not open, so the gate would block their run: they are reopened first.

// reopenRetried makes the items a run of job for day and subjects is about ready to run: those given up or confirmed
// without data are open again, counting from zero, and those that wait for their next try are due now. A job outside
// the ledger has none.
func (l *workLedger) reopenRetried(ctx context.Context, job string, day contracts.Day, subjects []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	keys, err := l.retryKeys(ctx, job, day, subjects)
	if err != nil {
		return err
	}
	now := l.host.clk.Now().UTC()
	var changed []workitem.Item
	for _, key := range keys {
		it, found, err := l.items.Get(ctx, key)
		if err != nil {
			return fmt.Errorf("read the item of %s: %w", key.SubjectKey, err)
		}
		again := workitem.Reask(it, now)
		// An item that waits for its next try is due now; its count of failures stays.
		if (again.State == workitem.StatePending || again.State == workitem.StateRetry) && again.NextTryAt.After(now) {
			again.NextTryAt = now
		}
		if found && again != it {
			changed = append(changed, again)
		}
	}
	return l.update(ctx, changed)
}

// retryKeys are the keys of the items a run of job for day and subjects is for. For compute_figures they are the
// computed items of the day. For a job of a set they are the items of the day and of the days without a session before
// it, the planned refresh of the day and the whole-history pulls up to the day. The caller holds mu.
func (l *workLedger) retryKeys(ctx context.Context, job string, day contracts.Day, subjects []string) ([]workitem.Key, error) {
	var keys []workitem.Key
	if baseIDOf(job) == jobCompute {
		for _, subject := range subjects {
			keys = append(keys, workitem.Key{DatasetID: readingsDataset, SubjectKey: subject, Day: day})
		}
		return keys, nil
	}
	if derived, ok := l.derivedOf(job); ok {
		for _, subject := range subjects {
			keys = append(keys, workitem.Key{DatasetID: derived.dataset(), SubjectKey: subject, Day: day})
		}
		return keys, nil
	}
	if days, ok := l.daySetOf(job); ok {
		for _, subject := range subjects {
			keys = append(keys, workitem.Key{DatasetID: days.dataset, SubjectKey: subject, Day: day})
		}
		return keys, nil
	}
	set, ok := l.setOf(job)
	if !ok {
		return nil, nil
	}
	rest, err := l.restBefore(ctx, set.calendar, day)
	if err != nil {
		return nil, err
	}
	for _, subject := range subjects {
		for d := rest; d <= day; d = addDays(d, 1) {
			keys = append(keys, workitem.Key{DatasetID: set.dataset, SubjectKey: subject, Day: d})
		}
		if set.refresh != "" {
			keys = append(keys, workitem.Key{DatasetID: set.refresh, SubjectKey: subject, Day: day})
		}
	}
	if !set.history {
		return keys, nil
	}
	pulls, err := l.pullKeys(ctx, set, day, subjects)
	if err != nil {
		return nil, err
	}
	return append(keys, pulls...), nil
}

// pullKeys are the keys of the whole-history pulls of the subjects up to day: that of a new stock, and those of
// splits when the store can list its finished items.
func (l *workLedger) pullKeys(ctx context.Context, set workSet, day contracts.Day, subjects []string) ([]workitem.Key, error) {
	var out []workitem.Key
	for _, subject := range subjects {
		out = append(out, workitem.Key{DatasetID: barsHistory, SubjectKey: subject, Day: set.start})
	}
	lister, ok := l.items.(data_health_page.WorkItems)
	if !ok {
		return out, nil
	}
	items, err := lister.Unfinished(ctx, day)
	if err != nil {
		return nil, fmt.Errorf("list the history items: %w", err)
	}
	for _, it := range items {
		if it.DatasetID == barsHistory && it.Day <= day && it.Day != set.start && slices.Contains(subjects, it.SubjectKey) {
			out = append(out, it.Key)
		}
	}
	return out, nil
}
