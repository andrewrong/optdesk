package data_health_page

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"

	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/gapview"
)

// funcGaps is a GapView that answers each dataset with a function.
type funcGaps func(ctx context.Context, dataset string) (gapview.Result, bool, error)

func (f funcGaps) Dataset(ctx context.Context, dataset string, _, _ completeness.ObservationDay) (gapview.Result, bool, error) {
	return f(ctx, dataset)
}

// oneMissing says 2026-03-09 lacks the one key expected of it.
func oneMissing(dataset string) gapview.Result {
	k := completeness.Key{Dataset: dataset, Subject: "s", Day: "2026-03-09"}
	return gapview.Result{Expected: []completeness.Key{k}, Gaps: []completeness.Gap{{Key: k}}}
}

var errGapRead = errors.New("dial postgres://user:secret@db/pages: refused")

func threeDatasets() *fakeReader {
	r := &fakeReader{sessions: weekdays("XNYS")}
	for _, ds := range []string{"obs.a", "obs.b", "obs.c"} {
		r.cells = append(r.cells, coverage.Cell{Day: "2026-03-09", Dataset: ds, Keys: 1, OK: 1, MissingKeys: []string{}})
	}
	return r
}

func failingB(_ context.Context, dataset string) (gapview.Result, bool, error) {
	if dataset == "obs.b" {
		return gapview.Result{}, true, errGapRead
	}
	return oneMissing(dataset), true, nil
}

func cellOf(t *testing.T, d Dataset, day string) Cell {
	t.Helper()
	for _, c := range d.Cells {
		if string(c.Day) == day {
			return c
		}
	}
	t.Fatalf("%s has no cell of %s", d.DatasetID, day)
	return Cell{}
}

func hasGap(d doc, reason string) bool {
	return slices.ContainsFunc(d.Gaps, func(g struct {
		Reason string `json:"reason"`
	}) bool {
		return g.Reason == reason
	})
}

// checkOnlyBFailed asserts that obs.a and obs.c show the store's gap and obs.b shows the ledger cell and the mark.
func checkOnlyBFailed(t *testing.T, d doc) {
	t.Helper()
	if hasGap(d, "coverage_unavailable") || len(d.Datasets) != 3 {
		t.Fatalf("gaps %+v, %d datasets", d.Gaps, len(d.Datasets))
	}
	for _, ds := range d.Datasets {
		c := cellOf(t, ds, "2026-03-09")
		failed := strings.Contains(ds.Label, "缺口读取失败")
		if ds.DatasetID == "obs.b" {
			if !failed || c.State != "ok" || c.OK != 1 {
				t.Errorf("obs.b: label %q cell %+v", ds.Label, c)
			}
		} else if failed || c.State != "missing" {
			t.Errorf("%s: label %q cell %+v", ds.DatasetID, ds.Label, c)
		}
	}
}

// covers: A1
func TestDatasetGapErrorIsolated(t *testing.T) {
	t.Parallel()
	in := input(threeDatasets(), nil, nil)
	in.Gaps = funcGaps(failingB)
	checkOnlyBFailed(t, build(t, in))
}

// warnLines builds the page and returns the WARN lines it logged; no line may hold the text of the error.
func warnLines(t *testing.T, in Input) []string {
	t.Helper()
	var buf bytes.Buffer
	in.Log = slog.New(slog.NewTextHandler(&buf, nil))
	build(t, in)
	if strings.Contains(buf.String(), "secret") || strings.Contains(buf.String(), "postgres://") {
		t.Errorf("the log holds the connection string: %s", buf.String())
	}
	var out []string
	for l := range strings.SplitSeq(buf.String(), "\n") {
		if strings.Contains(l, "level=WARN") {
			out = append(out, l)
		}
	}
	return out
}

// covers: A2
func TestDatasetGapErrorLogged(t *testing.T) {
	t.Parallel()
	in := input(threeDatasets(), nil, nil)
	in.Gaps = funcGaps(failingB)
	lines := warnLines(t, in)
	if len(lines) != 1 || !strings.Contains(lines[0], "dataset=obs.b") || !strings.Contains(lines[0], "status=gaps_failed") ||
		!strings.Contains(lines[0], "err=read_failed") {
		t.Fatalf("lines %q", lines)
	}
}

// brokenReader fails one read of the coverage and answers the others.
type brokenReader struct {
	*fakeReader
	cellsErr, newestErr error
}

func (b brokenReader) Cells(ctx context.Context, from, to contracts.Day) ([]coverage.Cell, error) {
	if b.cellsErr != nil {
		return nil, b.cellsErr
	}
	return b.fakeReader.Cells(ctx, from, to)
}

func (b brokenReader) NewestObservations(ctx context.Context) ([]coverage.Newest, error) {
	if b.newestErr != nil {
		return nil, b.newestErr
	}
	return b.fakeReader.NewestObservations(ctx)
}

// covers: A3
func TestCoverageErrorLogged(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		cov  coverage.Reader
		step string
	}{
		"cells":     {brokenReader{fakeReader: threeDatasets(), cellsErr: errGapRead}, "status=cells_failed"},
		"sessions":  {&fakeReader{err: errGapRead}, "status=sessions_failed"},
		"no reader": {nil, "status=reader_failed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := input(threeDatasets(), nil, nil)
			in.Cov = tc.cov
			d := build(t, in)
			if len(d.Datasets) != 0 || !hasGap(d, "coverage_unavailable") {
				t.Fatalf("%+v", d)
			}
			if lines := warnLines(t, in); len(lines) != 1 || !strings.Contains(lines[0], tc.step) {
				t.Fatalf("lines %q", lines)
			}
		})
	}
}

// The newest observations are another view than the coverage table: their failure leaves the table.
func TestNewestObservationsErrorKeepsTable(t *testing.T) {
	t.Parallel()
	in := input(threeDatasets(), nil, nil)
	in.Cov = brokenReader{fakeReader: threeDatasets(), newestErr: errGapRead}
	if d := build(t, in); len(d.Datasets) != 3 || hasGap(d, "coverage_unavailable") {
		t.Fatalf("%+v", d)
	}
	if lines := warnLines(t, in); len(lines) != 1 || !strings.Contains(lines[0], "status=newest_observations_failed") {
		t.Fatalf("lines %q", lines)
	}
}

// covers: A4
func TestDatasetGapTimeoutIsolated(t *testing.T) {
	t.Parallel()
	for name, honorsContext := range map[string]bool{"reader honors the deadline": true, "reader ignores it": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				defer close(release)
				in := input(threeDatasets(), nil, nil)
				in.Gaps = funcGaps(func(ctx context.Context, dataset string) (gapview.Result, bool, error) {
					if dataset != "obs.b" {
						return oneMissing(dataset), true, nil
					}
					done := ctx.Done()
					if !honorsContext {
						done = nil
					}
					select {
					case <-done:
						return gapview.Result{}, true, ctx.Err()
					case <-release:
						return oneMissing(dataset), true, nil
					case <-time.After(time.Hour):
						return oneMissing(dataset), true, nil
					}
				})
				// The fake clock of the bubble: the limit of one dataset passes well inside the 5 seconds of the page.
				page, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				checkOnlyBFailed(t, build(t, in))
				if page.Err() != nil {
					t.Error("the page took 5 seconds or more")
				}
			})
		})
	}
}

// Many datasets that hang cannot hold the page for more than 5 seconds.
func TestManyHangingDatasetsBoundThePage(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := &fakeReader{sessions: weekdays("XNYS")}
		for i := range 40 {
			r.cells = append(r.cells, coverage.Cell{Day: "2026-03-09", Dataset: fmt.Sprintf("obs.%02d", i), Keys: 1, OK: 1, MissingKeys: []string{}})
		}
		in := input(r, nil, nil)
		in.Gaps = funcGaps(func(ctx context.Context, _ string) (gapview.Result, bool, error) {
			<-ctx.Done()
			return gapview.Result{}, true, ctx.Err()
		})
		page, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		d := build(t, in)
		if page.Err() != nil || len(d.Datasets) != 40 {
			t.Fatalf("5 seconds passed: %v; %d datasets", page.Err() != nil, len(d.Datasets))
		}
	})
}
