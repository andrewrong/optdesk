package masterfilings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

type fakeClock struct{}

func (fakeClock) Now() time.Time { return time.Date(2026, 12, 24, 13, 30, 0, 0, time.UTC) }

// fakeSource lists the filings of each CIK and answers each fetch with a cover of the CIK's filer.
type fakeSource struct {
	lists    map[string][]sources.ThirteenFFiling
	names    map[string]string // filer name on the cover, by CIK
	listErr  map[string]error
	fetchErr map[string]error  // by accession
	notes    map[string]string // note of the filing, by accession
	fetched  []string
}

func (s *fakeSource) ListFilings(_ context.Context, cik string) ([]sources.ThirteenFFiling, error) {
	return slices.Clone(s.lists[cik]), s.listErr[cik]
}

func (s *fakeSource) FetchFiling(_ context.Context, cik, accession string) (sources.ThirteenFDocument, error) {
	s.fetched = append(s.fetched, accession)
	if err := s.fetchErr[accession]; err != nil {
		return sources.ThirteenFDocument{}, err
	}
	return sources.ThirteenFDocument{
		Cover: sources.ThirteenFCover{ManagerName: s.names[cik], ReportType: "13F HOLDINGS REPORT",
			TableEntryTotal: 1, TableValueTotal: 5000,
			OtherManagers: []sources.ThirteenFManager{{Seq: 1, Name: "Sub", CIK: "7", FileNumber: "028-1"}}},
		Rows: []sources.ThirteenFRow{{Issuer: "APPLE INC", CUSIP: "037833100", ValueUSD: 5000, Amount: 10,
			AmountType: "SH", OtherManagers: []int{1}}},
		FetchedAt: fakeClock{}.Now(),
		Note:      s.notes[accession],
	}, nil
}

// memStore keeps saved documents in the order they were saved.
type memStore struct{ saved []thirteenf.Document }

func (m *memStore) SaveFiling(_ context.Context, doc thirteenf.Document) (bool, error) {
	for _, d := range m.saved {
		if d.Filing.CIK == doc.Filing.CIK && d.Filing.Accession == doc.Filing.Accession {
			return false, nil
		}
	}
	m.saved = append(m.saved, doc)
	return true, nil
}

func (m *memStore) Filings(_ context.Context, cik string, from contracts.Day) ([]thirteenf.Filing, error) {
	var out []thirteenf.Filing
	for _, d := range m.saved {
		if d.Filing.CIK == cik && d.Filing.Period >= from {
			out = append(out, d.Filing)
		}
	}
	return out, nil
}

func (m *memStore) Filing(_ context.Context, cik, accession string) (thirteenf.Document, bool, error) {
	for _, d := range m.saved {
		if d.Filing.CIK == cik && d.Filing.Accession == accession {
			return d, true, nil
		}
	}
	return thirteenf.Document{}, false, nil
}

func (m *memStore) accessions() []string {
	var out []string
	for _, d := range m.saved {
		out = append(out, d.Filing.Accession)
	}
	return out
}

func listed(accession, form, period, filed string) sources.ThirteenFFiling {
	return sources.ThirteenFFiling{Accession: accession, Form: form, Period: contracts.Day(period),
		FilingDate: contracts.Day(filed), AcceptedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func manager(slug string, chain ...Link) Manager { return Manager{Slug: slug, Chain: chain} }

// run plans and runs the job over all its keys.
func run(t *testing.T, src sources.ThirteenFSource, st Store, managers ...Manager) contracts.JobResult {
	t.Helper()
	j, err := New(src, st, managers, fakeClock{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	keys, _, err := j.Plan(context.Background(), "2026-12-24")
	if err != nil {
		t.Fatal(err)
	}
	return j.Run(context.Background(), "2026-12-24", keys)
}

// covers: A3
func TestRunBackfillsFromStart(t *testing.T) {
	t.Parallel()
	src := &fakeSource{
		names: map[string]string{"100": "Alpha Capital LP", "200": "ALPHA HOLDINGS"},
		lists: map[string][]sources.ThirteenFFiling{
			"100": {
				listed("a-nt", "13F-NT", "2024-03-31", "2024-05-15"),
				listed("a-old", "13F-HR", "2023-09-30", "2023-11-14"),
				listed("a-first", "13F-HR", "2023-12-31", "2024-02-14"),
				listed("a-amend", "13F-HR/A", "2023-12-31", "2024-06-01"),
				listed("a-after", "13F-HR", "2024-09-30", "2024-11-14"),
			},
			"200": {
				listed("b-before", "13F-HR", "2024-06-30", "2024-08-14"),
				listed("b-first", "13F-HR", "2024-09-30", "2024-11-14"),
			},
		},
	}
	st := &memStore{}
	res := run(t, src, st, manager("alpha",
		Link{CIK: "100", To: "2024-06-30", NameMatch: "ALPHA"},
		Link{CIK: "200", From: "2024-09-30", NameMatch: "alpha"}))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	want := []string{"a-first", "a-nt", "a-amend", "b-first"}
	if !slices.Equal(st.accessions(), want) || !slices.Equal(src.fetched, want) {
		t.Fatalf("saved %v, fetched %v, want %v", st.accessions(), src.fetched, want)
	}
	got := st.saved[0]
	wantDoc := thirteenf.Document{
		Filing: thirteenf.Filing{CIK: "100", Accession: "a-first", Form: "13F-HR", Period: "2023-12-31",
			FilingDate: "2024-02-14", AcceptedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			ReportType: "13F HOLDINGS REPORT", ManagerName: "Alpha Capital LP", TableEntryTotal: 1,
			TableValueTotal: 5000, FetchedAt: fakeClock{}.Now()},
		Managers: []thirteenf.Manager{{Seq: 1, Name: "Sub", CIK: "7", FileNumber: "028-1"}},
		Holdings: []thirteenf.Holding{{Issuer: "APPLE INC", CUSIP: "037833100", ValueUSD: 5000, Amount: 10,
			AmountType: "SH", OtherManagers: []int{1}}},
	}
	if !reflect.DeepEqual(got, wantDoc) {
		t.Fatalf("saved %+v, want %+v", got, wantDoc)
	}
}

// covers: A4
func TestRunFetchesOnlyMissing(t *testing.T) {
	t.Parallel()
	first := listed("a-first", "13F-HR", "2023-12-31", "2024-02-14")
	src := &fakeSource{names: map[string]string{"100": "ALPHA"},
		lists: map[string][]sources.ThirteenFFiling{"100": {first}}}
	st := &memStore{}
	alpha := manager("alpha", Link{CIK: "100", NameMatch: "ALPHA"})
	if res := run(t, src, st, alpha); res.Err != nil {
		t.Fatal(res.Err)
	}
	src.lists["100"] = append(src.lists["100"], listed("a-next", "13F-HR", "2024-03-31", "2024-05-15"))
	src.fetched = nil
	if res := run(t, src, st, alpha); res.Err != nil || !slices.Equal(src.fetched, []string{"a-next"}) {
		t.Fatalf("result %+v fetched %v, want only a-next", res, src.fetched)
	}
	src.fetched = nil
	res := run(t, src, st, alpha)
	if res.Err != nil || len(src.fetched) != 0 {
		t.Fatalf("result %+v fetched %v, want success with no fetch", res, src.fetched)
	}
	// Nothing new is still done: the key is marked, whatever the counts.
	j, err := New(src, st, []Manager{alpha}, fakeClock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	pc, ok := j.(runner.Postcondition)
	if !ok {
		t.Fatal("the job states no postcondition")
	}
	if done, err := pc.Postcondition(context.Background(), "2026-12-24", "masters.filing", "cik:0000000100"); !done || err != nil {
		t.Fatalf("done %v err %v", done, err)
	}
}

// covers: A5
func TestRunRejectsWrongFiler(t *testing.T) {
	t.Parallel()
	src := &fakeSource{
		names: map[string]string{"100": "Somebody Else LLC"},
		lists: map[string][]sources.ThirteenFFiling{"100": {listed("a-first", "13F-HR", "2023-12-31", "2024-02-14")}},
	}
	st := &memStore{}
	res := run(t, src, st, manager("alpha", Link{CIK: "100", NameMatch: "ALPHA"}))
	if res.Err == nil || res.Err.Kind() != contracts.Permanent || !strings.Contains(res.Err.Error(), "ALPHA") {
		t.Fatalf("error %v, want a permanent one naming the expected filer", res.Err)
	}
	if len(st.saved) != 0 {
		t.Fatalf("saved %v", st.accessions())
	}
}

// covers: A6
func TestRunIsolatesFailures(t *testing.T) {
	t.Parallel()
	src := &fakeSource{
		names: map[string]string{"100": "ALPHA", "200": "BETA", "300": "GAMMA"},
		lists: map[string][]sources.ThirteenFFiling{
			"100": {
				listed("a-1", "13F-HR", "2023-12-31", "2024-02-14"),
				listed("a-2", "13F-HR", "2024-03-31", "2024-05-15"),
				listed("a-3", "13F-HR", "2024-06-30", "2024-08-14"),
			},
			"300": {listed("c-1", "13F-HR", "2023-12-31", "2024-02-14")},
		},
		listErr:  map[string]error{"200": errors.New("list: unreachable")},
		fetchErr: map[string]error{"a-2": &typedError{kind: contracts.Retryable, err: errors.New("timeout")}},
	}
	st := &memStore{}
	managers := []Manager{
		manager("alpha", Link{CIK: "100", NameMatch: "ALPHA"}),
		manager("beta", Link{CIK: "200", NameMatch: "BETA"}),
		manager("gamma", Link{CIK: "300", NameMatch: "GAMMA"}),
	}
	res := run(t, src, st, managers...)
	if res.Err == nil || res.Err.Kind() != contracts.Retryable {
		t.Fatalf("error %v, want a retryable one", res.Err)
	}
	for _, key := range []string{"cik:0000000100", "cik:0000000200"} {
		if !strings.Contains(res.Err.Error(), key) {
			t.Errorf("error %q does not name %s", res.Err, key)
		}
	}
	if want := []string{"a-1", "a-3", "c-1"}; !slices.Equal(st.accessions(), want) {
		t.Fatalf("saved %v, want %v", st.accessions(), want)
	}
	src.fetchErr, src.listErr, src.fetched = nil, nil, nil
	if res := run(t, src, st, managers...); res.Err != nil || !slices.Equal(src.fetched, []string{"a-2"}) {
		t.Fatalf("result %+v fetched %v, want only a-2", res, src.fetched)
	}
}

type brokenStore struct{ memStore }

func (*brokenStore) SaveFiling(context.Context, thirteenf.Document) (bool, error) {
	return false, errors.New("connection lost")
}

func TestRunStoreErrorIsRetryable(t *testing.T) {
	t.Parallel()
	src := &fakeSource{names: map[string]string{"100": "ALPHA"},
		lists: map[string][]sources.ThirteenFFiling{"100": {listed("a-1", "13F-HR", "2023-12-31", "2024-02-14")}}}
	res := run(t, src, &brokenStore{}, manager("alpha", Link{CIK: "100", NameMatch: "ALPHA"}))
	if res.Err == nil || res.Err.Kind() != contracts.Retryable {
		t.Fatalf("error %v, want a retryable one", res.Err)
	}
}

func TestRulesOfTheManifest(t *testing.T) {
	t.Parallel()
	j, err := New(&fakeSource{}, &memStore{}, []Manager{manager("alpha", Link{CIK: "100", NameMatch: "A"})}, fakeClock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := j.(runner.Ruled).Rules()
	if j.ID() != "master_filings" || r.Calendar != "XNYS" || r.Zone != "America/New_York" ||
		r.Offset != 8*time.Hour+30*time.Minute || r.RunBound != 40*time.Minute || r.RestartSensitive {
		t.Fatalf("id %s rules %+v", j.ID(), r)
	}
}

// covers: A4
func TestRunContinuesAfterBadFiling(t *testing.T) {
	t.Parallel()
	log, err := os.ReadFile("testdata/scheduler-failed-filings.txt")
	if err != nil {
		t.Fatal(err)
	}
	failed := regexp.MustCompile(`fetch ([0-9-]+): (.+)"`).FindAllStringSubmatch(string(log), -1)
	if len(failed) != 2 {
		t.Fatalf("log %q", log)
	}
	bad, other := failed[0][1], failed[1][1]
	for _, c := range []struct {
		name  string
		kinds [2]contracts.ErrorKind
		want  contracts.ErrorKind
	}{
		{"permanent", [2]contracts.ErrorKind{contracts.Permanent, contracts.Permanent}, contracts.Permanent},
		{"one retryable", [2]contracts.ErrorKind{contracts.Permanent, contracts.Retryable}, contracts.Retryable},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := &fakeSource{
				names: map[string]string{"100": "ALPHA"},
				lists: map[string][]sources.ThirteenFFiling{"100": {
					listed(bad, "13F-HR", "2023-12-31", "2024-02-14"),
					listed("a-2", "13F-HR", "2024-03-31", "2024-05-15"),
					listed(other, "13F-HR", "2024-06-30", "2024-08-14"),
					listed("a-4", "13F-HR", "2024-09-30", "2024-11-14"),
				}},
				fetchErr: map[string]error{
					bad:   &typedError{kind: c.kinds[0], err: errors.New(failed[0][2])},
					other: &typedError{kind: c.kinds[1], err: errors.New(failed[1][2])},
				},
			}
			st := &memStore{}
			res := run(t, src, st, manager("alpha", Link{CIK: "100", NameMatch: "ALPHA"}))
			if want := []string{"a-2", "a-4"}; !slices.Equal(st.accessions(), want) {
				t.Errorf("saved %v, want %v", st.accessions(), want)
			}
			if res.Err == nil || res.Err.Kind() != c.want || res.Returned != 4 || res.Usable != 2 {
				t.Fatalf("result %+v, want kind %v, 2 of 4 usable", res, c.want)
			}
			for _, want := range []string{"cik:0000000100", bad, other} {
				if !strings.Contains(res.Err.Error(), want) {
					t.Errorf("error %q does not name %s", res.Err, want)
				}
			}
		})
	}
}

// covers: A5
func TestRunLogsFilingNotes(t *testing.T) {
	t.Parallel()
	const note = `otherManager: dropped "NONE" in 3 rows`
	src := &fakeSource{
		names: map[string]string{"100": "ALPHA"},
		lists: map[string][]sources.ThirteenFFiling{"100": {
			listed("a-1", "13F-HR", "2023-12-31", "2024-02-14"),
			listed("a-2", "13F-HR", "2024-03-31", "2024-05-15"),
		}},
		notes: map[string]string{"a-2": note},
	}
	var out bytes.Buffer
	st := &memStore{}
	j, err := New(src, st, []Manager{manager("alpha", Link{CIK: "100", NameMatch: "ALPHA"})}, fakeClock{},
		slog.New(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(context.Background(), "2026-12-24", []contracts.ExpectedKey{{SubjectKey: "cik:0000000100"}})
	if res.Err != nil || res.Usable != 2 || len(st.saved) != 2 {
		t.Fatalf("result %+v, saved %v", res, st.accessions())
	}
	var warning struct{ Level, CIK, Accession, Note string }
	// One warning only: a second line would not decode.
	if err := json.Unmarshal(out.Bytes(), &warning); err != nil {
		t.Fatalf("log %q: %v", out.String(), err)
	}
	if warning.Level != "WARN" || warning.CIK != "100" || warning.Accession != "a-2" || warning.Note != note {
		t.Errorf("warning %+v", warning)
	}
}
