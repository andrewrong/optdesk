// completion_recorded.go finds what the plan has and the work ledger has no item of, and words the items given up.
package data_health_page

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// The datasets whose every planned object has an item in the ledger. A value is true for the option quotes, which are
// planned on every session: a session without a plan record is one the scheduler never saw. The other datasets of the
// ledger have no item for a value that was stored without one: only the coverage says such an object is missing.
var itemDatasets = map[string]bool{
	"obs.option_open": true, "obs.option_open.jp": true, "obs.option_eod": true, "obs.option_eod_jp": true,
	"obs.option_eod_index": true, "obs.quote_snapshot": true,
	"master.option_contract": false, "master.option_contract.jp": false, "master.option_contract.gap": false,
	"plan.option_open_item": false, "plan.option_open_item.jp": false, "master.option_list": false,
	"master.option_list.jp": false, accountDataset: false, "account.position_mark": false,
	"account.position_mark.jp": false, "optionledger.flex_trade_row": false,
}

// batchKeyPrefix starts the keys of the runs of the pull from before it was kept by stock: they name no object.
const batchKeyPrefix = "batch-"

// statementKey is the one planned key of the statements, whose items are one for each account.
const statementKey = "flex"

// planKey is the key the plan has for the object of an item.
func planKey(dataset, subject string) string {
	if dataset == accountDataset && subject != snapshotSubject {
		return statementKey
	}
	return subject
}

var receivedPattern = regexp.MustCompile(zhReceived)

// givenUpReason says why an item was given up: the source failed, it gave too little, or nothing was ever asked.
func givenUpReason(w workitemapi.Item) string {
	if got := receivedPattern.FindString(w.SourceReply); got != "" {
		return fmt.Sprintf(zhWhyShortFmt, got)
	}
	// A cutoff without a try and without an answer: the window passed before anything was asked.
	cutOff := w.LastTryAt.IsZero() && w.Attempts == 0 && !strings.Contains(w.SourceReply, "last answer:") &&
		(w.SourceReply == "" || strings.HasPrefix(w.SourceReply, "deadline "))
	if cutOff || strings.Contains(w.SourceReply, zhNeverPulled) {
		return zhNeverPulled
	}
	return zhWhySourceError
}

type datasetDay struct {
	dataset string
	day     contracts.Day
}

// planned and recorded objects of the days, by dataset and day.
type recordCount struct {
	planned map[datasetDay]int
	// missing are the keys the coverage names as not there, unnamed the number it counts missing and does not name.
	missing map[datasetDay][]string
	unnamed map[datasetDay]int
	// subjects are those of the items, keys the planned keys they stand for.
	subjects, keys map[datasetDay]map[string]bool
	// active are the datasets with a plan or an item in the lookback: the others have no job at work here.
	active map[string]bool
}

func countRecords(cells []coverage.Cell, recorded []workitemapi.Key) recordCount {
	n := recordCount{planned: map[datasetDay]int{}, missing: map[datasetDay][]string{}, unnamed: map[datasetDay]int{},
		subjects: map[datasetDay]map[string]bool{}, keys: map[datasetDay]map[string]bool{}, active: map[string]bool{}}
	for _, c := range cells {
		k := datasetDay{c.Dataset, c.Day}
		named := slices.Concat(c.MissingKeys, c.MissedKeys, c.UnfillableKeys)
		// The readings dataset is shared: only its implied volatility keys are of the ledger, and the page counts the
		// others it does not name from the plan.
		if c.Dataset == readingDataset {
			named = slices.DeleteFunc(named, func(s string) bool { return !strings.HasPrefix(s, ivKeyPrefix) })
		} else {
			n.unnamed[k] += max(c.Missing-len(c.MissingKeys), 0)
		}
		n.planned[k] += c.Keys
		n.missing[k] = append(n.missing[k], named...)
		n.active[c.Dataset] = n.active[c.Dataset] || c.Keys > 0
	}
	for _, key := range recorded {
		k := datasetDay{key.DatasetID, key.Day}
		if n.subjects[k] == nil {
			n.subjects[k], n.keys[k] = map[string]bool{}, map[string]bool{}
		}
		n.subjects[k][key.SubjectKey] = true
		n.keys[k][planKey(key.DatasetID, key.SubjectKey)] = true
		n.active[key.DatasetID] = true
	}
	return n
}

// unrecorded lists what the plan of the days of the page has and the ledger has no item of, object by object: nothing
// says it is done. It waits while its window lasts and was never pulled once the window has passed.
func (r *completionRead) unrecorded(ctx context.Context, cells []coverage.Cell) error {
	if len(r.days) == 0 {
		return nil
	}
	n := countRecords(cells, r.recorded)
	for _, dataset := range slices.Sorted(maps.Keys(ledgerJobs)) {
		job := r.jobByID(ledgerJobs[dataset].job)
		if job == nil {
			continue
		}
		days, err := r.sessionsOf(ctx, job.Calendar)
		if err != nil {
			return err
		}
		today, _, _ := jobToday(job, r.in.Now, r.in.Today)
		latest, err := r.latestDay(ctx, job)
		if err != nil {
			return err
		}
		_, every := itemDatasets[dataset]
		for _, day := range days {
			// A day of a stored value whose time has not come says nothing yet.
			if day < r.days[0] || day > today || (!every && day > latest) {
				continue
			}
			if err := r.unrecordedOn(ctx, job, datasetDay{dataset, day}, n); err != nil {
				return err
			}
		}
	}
	return nil
}

// unrecordedOn lists what is missing of one dataset on one day. job is the job of the dataset.
func (r *completionRead) unrecordedOn(ctx context.Context, job *Job, k datasetDay, n recordCount) error {
	strict, every := itemDatasets[k.dataset]
	var names []string
	var missing int
	if every {
		var err error
		if names, missing, err = r.unrecordedObjects(ctx, k, n); err != nil {
			return err
		}
		// A session of the option quotes with no plan and no item whose window passed: the scheduler was not there.
		if strict && n.planned[k] == 0 && len(n.subjects[k]) == 0 && n.active[k.dataset] &&
			r.windowPassed(ctx, job, k.day, "") {
			missing = max(missing, 1)
		}
	} else {
		names, missing = n.missingValues(k)
	}
	if missing <= 0 {
		return nil
	}
	runs, err := r.runsOfKeys(ctx, k.dataset, k.day)
	if err != nil {
		return err
	}
	if !every {
		names = n.nameUnpublished(k, names, missing, runs)
	}
	r.addUnrecorded(ctx, job, k, names, missing, runs)
	return nil
}

// missingValues are the objects of a dataset of stored values that the coverage says are missing and no item holds.
func (n recordCount) missingValues(k datasetDay) ([]string, int) {
	names := slices.DeleteFunc(slices.Clone(n.missing[k]), func(s string) bool { return n.subjects[k][s] })
	slices.Sort(names)
	names = slices.Compact(names)
	// An item of a key the coverage does not name may be one of those it only counts.
	others := 0
	for s := range n.subjects[k] {
		if !slices.Contains(n.missing[k], s) {
			others++
		}
	}
	return names, len(names) + max(n.unnamed[k]-others, 0)
}

// nameUnpublished adds to names, up to missing, the keys without an item whose newest run found the value not
// published yet: the coverage counts them and may not name them.
func (n recordCount) nameUnpublished(
	k datasetDay, names []string, missing int, runs map[string][]runview.Row,
) []string {
	if k.dataset == readingDataset {
		return names
	}
	for _, s := range slices.Sorted(maps.Keys(runs)) {
		var probe OpenItem
		if len(names) < missing && !n.subjects[k][s] && !slices.Contains(names, s) && !judgeRuns(&probe, runs[s]) {
			names = append(names, s)
		}
	}
	return names
}

// unrecordedObjects are the planned objects of k that have no item: those the coverage or else a run of the option
// quotes names, and their number: one that ran counts whatever the items of other keys do. The batches of a pull
// from before it was kept by stock name no object, so a day of them with an item is taken as recorded: its items
// were recorded for every stock of the plan at once.
func (r *completionRead) unrecordedObjects(ctx context.Context, k datasetDay, n recordCount) ([]string, int, error) {
	var runs []string
	if itemDatasets[k.dataset] {
		of, err := r.runsOfKeys(ctx, k.dataset, k.day)
		if err != nil {
			return nil, 0, err
		}
		runs = slices.Sorted(maps.Keys(of))
	}
	isBatch := func(s string) bool { return strings.HasPrefix(s, batchKeyPrefix) }
	count := n.planned[k] - len(n.keys[k])
	if len(n.keys[k]) > 0 && (slices.ContainsFunc(runs, isBatch) || slices.ContainsFunc(n.missing[k], isBatch)) {
		count = 0
	}
	recorded := func(s string) bool { return n.keys[k][s] || isBatch(s) }
	names := slices.DeleteFunc(slices.Clone(n.missing[k]), recorded)
	slices.Sort(names)
	names = slices.Compact(names)
	// What the coverage or a run names is missing whatever the count says.
	for _, s := range runs {
		if !recorded(s) && !slices.Contains(names, s) {
			names = append(names, s)
		}
	}
	return names, max(count, len(names)), nil
}

// windowPassed says the job asks for the subject on day no more.
func (r *completionRead) windowPassed(ctx context.Context, job *Job, day contracts.Day, subject string) bool {
	if r.in.WindowEnd != nil {
		if end, ok := r.in.WindowEnd(ctx, job.ID, day, subject); ok {
			return !r.in.Now.Before(end)
		}
	}
	today, _, _ := jobToday(job, r.in.Now, r.in.Today)
	return day < today
}

// addUnrecorded lists missing objects of k, by name as far as they have one. of is the job of the dataset, runs are
// those of the day by key.
func (r *completionRead) addUnrecorded(ctx context.Context, of *Job, k datasetDay, names []string, missing int,
	runs map[string][]runview.Row,
) {
	names = names[:min(len(names), missing)]
	for _, s := range names {
		r.addMissing(ctx, of, k, s, itemName(jobName(of.ID), s), 1, runs[s])
	}
	switch rest := missing - len(names); {
	case rest == 1 && len(names) == 0:
		r.addMissing(ctx, of, k, "", jobName(of.ID), 1, nil)
	case rest > 0:
		r.addMissing(ctx, of, k, "", fmt.Sprintf(zhNameUnnamed, jobName(of.ID), rest), rest, nil)
	}
}

// addMissing lists one missing object, or count of them without a name. Without a run it was never pulled, or it
// waits for its window; with runs they say why.
func (r *completionRead) addMissing(ctx context.Context, of *Job, k datasetDay, subject, name string, count int,
	runs []runview.Row,
) {
	job := of
	if subject != "" {
		if j, _ := r.jobOfItem(workitemapi.Item{DatasetID: k.dataset, SubjectKey: subject}); j != nil {
			job = j
		}
	}
	it := OpenItem{Job: job.ID, Subject: subject, Day: k.day, RunDay: k.day, Name: name, Count: count,
		Reason: zhNeverPulled, NextTry: zhNextNever, level: LevelDown}
	passed := r.windowPassed(ctx, job, k.day, subject)
	if !passed {
		it.Reason, it.NextTry, it.level = zhWhyPending, zhNextPlanned, LevelWarn
	}
	if len(runs) > 0 {
		_, planned := itemDatasets[k.dataset]
		// A value of the past may still be published; the quotes of a window that passed may not.
		if !reasonOfRuns(&it, runs) && (!planned || !passed) {
			it.Reason, it.WhyNot, it.NextTry, it.waiting = zhWhyNotPublished, zhWhyNotPublished, zhNextPlanned, true
			r.open = append(r.open, it)
			return
		}
	}
	switch {
	case passed:
		// The quotes of a window that passed are gone, also on its own day.
		it.WhyNot = r.whyNot(job, it)
		if it.WhyNot == "" && categoryKey(job.ID) == keyOptions {
			it.WhyNot = zhWhyWindow
		}
	default:
		it.WhyNot = it.Reason
	}
	it.Retryable = it.WhyNot == ""
	r.mark(job.ID, k.day, it.level)
	r.open = append(r.open, it)
}

// reasonOfRuns words a missing object that was asked for, the runs given newest last. It is false when the newest
// run only found the value not published yet.
func reasonOfRuns(it *OpenItem, runs []runview.Row) bool {
	it.Reason = zhWhyMissing
	if !judgeRuns(it, runs) {
		return false
	}
	if it.Reason == zhWhyMissing && runs[len(runs)-1].ErrorCode != "" {
		it.Reason = zhWhySourceError
	}
	return true
}
