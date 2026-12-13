package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Design: docs/design/sources-check.md.

// checkDatasets are the datasets `ot sources check` takes and the jobs that fetch them.
var checkDatasets = map[string]string{"price_bar": jobBarsRefresh, "fx_rate": jobFxRefresh, "series_point": jobFredSeries}

const srcCheckUsage = "usage: ot sources check <price_bar|fx_rate|series_point> <YYYY-MM-DD> [--subject <id>]"

// Exit codes of `ot sources check`: 0 no difference, 1 differences, 2 a fetch or a setup failed.
const (
	checkExitDiff = 1
	checkExitFail = 2
)

// checkArgs are the parsed arguments of `ot sources check`.
type checkArgs struct {
	dataset, day, subject string
}

func parseCheckArgs(args []string) (checkArgs, error) {
	var c checkArgs
	var pos []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--subject" && i+1 < len(args):
			i++
			c.subject = args[i]
		case strings.HasPrefix(a, "--subject="):
			c.subject = strings.TrimPrefix(a, "--subject=")
		case strings.HasPrefix(a, "-"):
			return c, errors.New(srcCheckUsage)
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) != 2 {
		return c, errors.New(srcCheckUsage)
	}
	c.dataset, c.day = pos[0], pos[1]
	if _, ok := checkDatasets[c.dataset]; !ok {
		return c, errors.New(srcCheckUsage)
	}
	if _, err := time.Parse(dayLayout, c.day); err != nil {
		return c, fmt.Errorf("day %q is not YYYY-MM-DD", c.day)
	}
	return c, nil
}

// runSourcesCheck is `ot sources check`: the production jobs of the dataset are built by the production wiring over
// stores that keep their writes in memory, run for the day, and what they fetched is compared with the stored rows.
func runSourcesCheck(a *app, args []string) error {
	c, err := parseCheckArgs(args)
	if err != nil {
		return err
	}
	if a.profile.Name == "demo" {
		return errors.New("sources check needs a real profile; the demo profile opens no store")
	}
	cfg, err := loadConfig(a, true)
	if err != nil {
		return &exitError{code: checkExitFail, err: err}
	}
	cp := newCheckCapture()
	a.capture = cp
	defer func() { a.capture = nil }()
	ctx := context.Background()
	var rep checkReport
	err = withWiring(ctx, a, a.deps.newClock(), cfg, nil, func(w wiring) error {
		rep = checkWired(ctx, w, cp, c)
		return nil
	})
	if err != nil {
		return &exitError{code: checkExitFail, err: err}
	}
	return rep.finish(a.stdout, c)
}

// checkReport is what one check found.
type checkReport struct {
	compared int
	diffs    []checkDiff
	failures []string
}

// finish prints the report and returns the exit error of its outcome.
func (r checkReport) finish(w io.Writer, c checkArgs) error {
	head := "sources check " + c.dataset + " " + c.day
	for _, f := range r.failures {
		_, _ = fmt.Fprintf(w, "%s: fetch failed: %s\n", head, f)
	}
	for _, d := range r.diffs {
		_, _ = fmt.Fprintf(w, "%s: %s\n", head, d)
	}
	switch {
	case len(r.failures) > 0:
		return &exitError{code: checkExitFail, err: fmt.Errorf("sources check: %d fetch failures", len(r.failures))}
	case len(r.diffs) > 0:
		return &exitError{code: checkExitDiff, err: fmt.Errorf("sources check: %d differences", len(r.diffs))}
	}
	_, _ = fmt.Fprintf(w, "%s: no difference (%d rows compared)\n", head, r.compared)
	return nil
}

// checkWired runs the jobs of the dataset the wiring built and compares what they fetched with the store.
func checkWired(ctx context.Context, w wiring, cp *checkCapture, c checkArgs) checkReport {
	var rep checkReport
	base := checkDatasets[c.dataset]
	var keys []contracts.ExpectedKey
	for _, j := range w.jobs {
		if !strings.HasPrefix(j.ID(), base) {
			continue
		}
		if reason := w.off[j.ID()]; reason != "" {
			rep.failures = append(rep.failures, fmt.Sprintf("job %s is left out: %s", j.ID(), reason))
			continue
		}
		if reason := w.barsOff; reason != "" && c.dataset != "series_point" {
			rep.failures = append(rep.failures, fmt.Sprintf("job %s is left out: %s", j.ID(), reason))
			continue
		}
		planned, _, err := j.Plan(ctx, contracts.Day(c.day))
		if err != nil {
			rep.failures = append(rep.failures, fmt.Sprintf("job %s plan: %v", j.ID(), err))
			continue
		}
		for _, k := range planned {
			if c.subject != "" && k.SubjectKey != c.subject {
				continue
			}
			keys = append(keys, k)
			cp.record(true)
			res := j.Run(ctx, contracts.Day(c.day), []contracts.ExpectedKey{k})
			cp.record(false)
			if res.Err != nil {
				rep.failures = append(rep.failures, fmt.Sprintf("job %s key %s: %s: %v", j.ID(), k.SubjectKey, res.Err.Kind(), res.Err))
			}
		}
	}
	if len(keys) == 0 && len(rep.failures) == 0 {
		rep.failures = append(rep.failures, "no key of the dataset is planned for the day"+subjectNote(c.subject))
	}
	stored, fetched, err := cp.rows(ctx, c, keys)
	if err != nil {
		rep.failures = append(rep.failures, "read the stored rows: "+err.Error())
		return rep
	}
	rep.compared = len(stored) + len(fetched) - len(commonKeys(stored, fetched))
	rep.diffs = diffRows(stored, fetched)
	return rep
}

func subjectNote(subject string) string {
	if subject == "" {
		return ""
	}
	return " for subject " + subject
}

func commonKeys(a, b map[string]checkRow) []string {
	var out []string
	for k := range a {
		if _, ok := b[k]; ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}
