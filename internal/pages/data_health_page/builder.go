// builder.go reads the coverage and builds the document of the page (docs/design/data-health.md, entry 5).
package data_health_page

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/store/coverage"
)

const (
	dayFormat    = "2006-01-02"
	defaultCal   = instrumentclass.CalendarUS
	hoursPerDay  = 24
	versionOfDoc = 1
)

// Build returns the JSON of page.data_health_page.v1. A coverage.Reader error gives the gap coverage_unavailable
// and no dataset, never an error.
func Build(ctx context.Context, in Input) ([]byte, error) {
	vm := viewModel{Schema: pageName, SchemaVersion: versionOfDoc, RunID: runID, BuiltAt: in.Now.Format(timeLayout),
		FailuresNote: zhFailuresNote, FailuresNone: zhFailuresNone, Datasets: []Dataset{}, Glossary: glossary(), OverwriteNote: zhOverwriteNote, Gaps: []Gap{}}
	if in.Form != nil {
		vm.Form = &formVM{PostPath: in.Form.PostPath, Expires: in.Form.Expires, MAC: in.Form.MAC}
	}
	vm.Running = runningLines(ctx, in)
	vm.Gateways = gatewayRows(in.Now.In(in.zone()), in.Gateways)
	datasets, failuresOK, err := datasetRows(ctx, in)
	if err != nil {
		vm.Gaps = append(vm.Gaps, Gap{Kind: "gap", Reason: gapReason, Text: zhCoverageGapText})
	} else {
		vm.Datasets = datasets
		if !failuresOK {
			vm.Gaps = append(vm.Gaps, Gap{Kind: "gap", Reason: gapFailures, Text: gapFailuresText})
		}
	}
	dcBlock, dcGap := dataCheckBlock(ctx, in)
	vm.DataCheck = dcBlock
	if dcGap != nil {
		vm.Gaps = append(vm.Gaps, *dcGap)
	}
	block, gap := optionOpenBlock(ctx, in.OptionOpen, in.Today, in.Now)
	vm.OptionOpen = block
	if gap != nil {
		vm.Gaps = append(vm.Gaps, *gap)
	}
	vm.Completion = completionBlock(ctx, in)
	return json.Marshal(vm)
}

// completionBlock is the completion block, nil when a source of it cannot be read; the rest of the page stays.
func completionBlock(ctx context.Context, in Input) *CompletionVM {
	c, err := CompletionOf(ctx, in)
	if err != nil {
		logReadFailure(in, stepCompletion, "", err)
		return nil
	}
	if c == nil {
		return nil
	}
	return &c.Block
}

var errNoReader = errors.New("data_health_page: no coverage reader")

// datasetRows builds the dataset rows; failuresOK is false when the repeated failures could not be read (the
// reader lacks coverage.FailureReader, or its read failed) and the rows then carry empty lists.
func datasetRows(ctx context.Context, in Input) (out []Dataset, failuresOK bool, err error) {
	if in.Cov == nil {
		logReadFailure(in, stepReader, "", errNoReader)
		return nil, false, errNoReader
	}
	windows, from, err := windowsByCalendar(ctx, in)
	if err != nil {
		logReadFailure(in, stepSessions, "", err)
		return nil, false, err
	}
	rows, err := in.Cov.Cells(ctx, from, in.Today)
	if err != nil {
		logReadFailure(in, stepCells, "", err)
		return nil, false, err
	}
	// The newest observations are not of the coverage table: without them the rows stay and the FRED row is marked.
	newest, newestErr := in.Cov.NewestObservations(ctx)
	if newestErr != nil {
		newest = nil
		logReadFailure(in, stepNewest, "", newestErr)
	}
	ids := datasetIDs(rows)
	failures, failuresOK := readFailures(ctx, in, ids, windows)
	first := map[string]contracts.Day{}
	for _, id := range ids {
		if days := windows[calendarOf(in, id, windows)]; len(days) > 0 {
			first[id] = days[0]
		}
	}
	gaps := readGaps(ctx, in, first)
	out = make([]Dataset, 0, len(ids))
	for _, id := range ids {
		d := datasetRow(in, id, rows, windows, newest, gaps[id])
		if newestErr != nil && id == fredDataset {
			d.Label += zhNewestReadFailed
		}
		d.Repeated, d.FailuresTotal, d.FailuresHidden, d.FailuresHiddenText = failureView(failures[id])
		out = append(out, d)
	}
	return out, failuresOK, nil
}

// windowsByCalendar returns the window days of each calendar the jobs use and the oldest day of all of them.
func windowsByCalendar(ctx context.Context, in Input) (map[string][]contracts.Day, contracts.Day, error) {
	cals := map[string]bool{defaultCal: len(in.Jobs) == 0}
	for _, j := range in.Jobs {
		if j.Calendar != "" {
			cals[j.Calendar] = true
		}
	}
	today, err := time.Parse(dayFormat, string(in.Today))
	if err != nil {
		return nil, "", err
	}
	lookback := contracts.Day(today.AddDate(0, 0, -coverage.LookbackDays).Format(dayFormat))
	windows := map[string][]contracts.Day{}
	from := in.Today
	for cal, used := range cals {
		if !used {
			continue
		}
		sessions, err := in.Cov.Sessions(ctx, cal, lookback, in.Today)
		if err != nil {
			return nil, "", err
		}
		days := WindowDays(sessions, in.Today)
		windows[cal] = days
		if len(days) > 0 && days[0] < from {
			from = days[0]
		}
	}
	return windows, from, nil
}

func datasetIDs(rows []coverage.Cell) []string {
	seen := map[string]bool{}
	ids := []string{}
	for _, r := range rows {
		if !seen[r.Dataset] {
			seen[r.Dataset] = true
			ids = append(ids, r.Dataset)
		}
	}
	sort.Strings(ids)
	return ids
}

// jobOf is the first job, in Jobs order, that lists the dataset (Decision 17); nil when none does.
func jobOf(jobs []Job, dataset string) *Job {
	for i := range jobs {
		if slices.Contains(jobs[i].Datasets, dataset) {
			return &jobs[i]
		}
	}
	return nil
}

// jpCalendar is the calendar of the job that stores the JP keys of a dataset two jobs list.
const jpCalendar = instrumentclass.CalendarJP

// applyDataset is Apply with the job of jobOf, except that a cell whose missing keys are all "edinet:" keys takes the
// verdict of the job of the dataset with calendar XTKS, since only that job writes JP keys.
func applyDataset(cells []Cell, jobs []Job, dataset string, form *Form, now time.Time, today contracts.Day) {
	job := jobOf(jobs, dataset)
	Apply(cells, job, form, now, today)
	var jp *Job
	for i := range jobs {
		if jobs[i].Calendar != jpCalendar {
			continue
		}
		for _, d := range jobs[i].Datasets {
			if d == dataset {
				jp = &jobs[i]
			}
		}
		if jp != nil {
			break
		}
	}
	if jp == nil || jp == job {
		return
	}
	for i := range cells {
		if onlyJPKeys(cells[i].MissingKeys) {
			Apply(cells[i:i+1], jp, form, now, today)
		}
	}
}

func onlyJPKeys(keys []string) bool {
	if len(keys) == 0 {
		return false
	}
	for _, k := range keys {
		if !strings.HasPrefix(k, "edinet:") {
			return false
		}
	}
	return true
}

func datasetRow(in Input, id string, rows []coverage.Cell, windows map[string][]contracts.Day, newest []coverage.Newest, gap gapRead) Dataset {
	job := jobOf(in.Jobs, id)
	cal := calendarOf(in, id, windows)
	var jobID *string
	if job != nil {
		jobID = &job.ID
	}
	cells := DatasetCells(rows, id, windows[cal])
	label := id
	var overdue map[contracts.Day]bool
	var dataDate contracts.Day
	// A failed gap read leaves the cells of the ledger and marks the row; a dataset without a contract keeps them.
	switch {
	case gap.err != nil:
		label += zhGapReadFailed
		logReadFailure(in, stepGaps, id, gap.err)
	case gap.ok:
		overdue, dataDate = gapCells(gap.res, cells), contracts.Day(gap.res.DataDate)
	}
	applyDataset(cells, in.Jobs, id, in.Form, in.Now, in.Today)
	LateText(id, cells, windows[cal], newest)
	sayOverdue(cells, overdue)
	gaps := GapDays(cells)
	d := Dataset{DatasetID: id, Label: label, JobID: jobID, Calendar: cal, GapDays: len(gaps),
		RepairAll: RepairAll(gaps, in.Form), Newest: []Newest{}, Cells: cells}
	if id == fredDataset {
		d.Newest = newestRows(newest, in.Today)
	}
	if dataDate != "" {
		d.Newest = storeNewest(id, dataDate, in.Today)
	}
	return d
}

// newestRows gives the age in days of each series' newest observation at today, ordered by series id.
func newestRows(newest []coverage.Newest, today contracts.Day) []Newest {
	t, err := time.Parse(dayFormat, string(today))
	out := []Newest{}
	if err != nil {
		return out
	}
	for _, n := range newest {
		age := 0
		if d, err := time.Parse(dayFormat, string(n.Day)); err == nil {
			if a := int(t.Sub(d) / (hoursPerDay * time.Hour)); a > 0 {
				age = a
			}
		}
		out = append(out, Newest{SeriesID: n.SeriesID, Day: n.Day, AgeDays: age})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SeriesID < out[j].SeriesID })
	return out
}

// storeNewest is the newest row of a dataset with a contract: the data date the store holds, with its age at today.
func storeNewest(id string, day, today contracts.Day) []Newest {
	return newestRows([]coverage.Newest{{SeriesID: id, Day: day}}, today)
}
