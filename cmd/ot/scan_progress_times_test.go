package main

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

type spRowsOpen struct{ rows []contracts.OptionOpen }

func (o spRowsOpen) OptionOpen(context.Context, contracts.Day) ([]contracts.OptionOpen, error) {
	return o.rows, nil
}

// The first and last scan time of the planned contracts, on the real rows of testdata; a row outside the plan is
// not part of the scan.
// covers: A4
func TestScanProgressTimes(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/option_open_1224.txt")
	if err != nil {
		t.Fatal(err)
	}
	var rows []contracts.OptionOpen
	var ids []int
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n")[1:] {
		f := strings.Split(line, "\t")
		id, err1 := strconv.Atoi(f[2])
		at, err2 := time.Parse("2006-01-02 15:04:05.999999-07", f[5])
		if err1 != nil || err2 != nil {
			t.Fatalf("bad sample line %q: %v %v", line, err1, err2)
		}
		ids = append(ids, id)
		rows = append(rows, contracts.OptionOpen{InstrumentID: id, Status: 1, ReceivedAt: at.UTC()})
	}
	rows = append(rows, contracts.OptionOpen{InstrumentID: 1, ReceivedAt: time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)})
	read := scanProgressReader(spPlan{bySlot: map[string][]int{"0945": ids}}, spRowsOpen{rows}, nil, candidatesClock.Now())
	for _, r := range read(context.Background()) {
		if r.Market != "us" {
			continue
		}
		first := time.Date(2026, 12, 24, 14, 52, 50, 228591000, time.UTC)
		last := time.Date(2026, 12, 24, 14, 52, 50, 229422000, time.UTC)
		if !r.First.Equal(first) || !r.Last.Equal(last) {
			t.Errorf("first %v last %v, want %v and %v", r.First, r.Last, first, last)
		}
		return
	}
	t.Fatal("no us read")
}

type spCountingOpen struct{ reads map[contracts.Day]int }

func (o spCountingOpen) OptionOpen(_ context.Context, day contracts.Day) ([]contracts.OptionOpen, error) {
	o.reads[day]++
	return []contracts.OptionOpen{{InstrumentID: 11}}, nil
}

// The scan progress and the quote times of one page share one read of the stored open rows of a day.
func TestCandidatesSiteReadsOpenRowsOnce(t *testing.T) {
	t.Parallel()
	f := newCandidatesFixture(t, "")
	open := spCountingOpen{reads: map[contracts.Day]int{}}
	rd := siteReaders{cands: demoCandidates{}, plan: spPlan{bySlot: map[string][]int{"0945": {11}, "0905": {11}}}, open: open}
	h := siteHandler(f.a, candidatesClock, "2026-11-05", rd, echoHandler, http.NotFoundHandler())
	if rec := candidatesGet(t, h, http.MethodGet, "/"+siteCandidatesRoute); rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	if f.gotAll.OpenRows == nil || f.gotAll.ScanProgress == nil {
		t.Fatal("open rows not wired")
	}
	reads := f.gotAll.ScanProgress(context.Background())
	if len(reads) != 2 || len(open.reads) == 0 {
		t.Fatalf("reads = %+v", reads)
	}
	for day := range open.reads {
		if _, err := f.gotAll.OpenRows.OptionOpen(context.Background(), day); err != nil {
			t.Fatal(err)
		}
		if open.reads[day] != 1 {
			t.Errorf("%s read %d times", day, open.reads[day])
		}
	}
}
