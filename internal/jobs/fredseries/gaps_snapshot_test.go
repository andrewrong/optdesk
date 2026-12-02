package fredseries

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

type snapshot struct {
	AsOf    string              `json:"as_of"`
	Missing map[string][]string `json:"missing"`
}

func loadSnapshot(t *testing.T) snapshot {
	t.Helper()
	b, err := os.ReadFile("testdata/gaps_2026-12-02.json")
	if err != nil {
		t.Fatal(err)
	}
	var s snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// seeded is a store holding a value for every expected key of the contracts except the snapshot's missing days.
func seeded(t *testing.T, s snapshot) *observationmem.Memory {
	t.Helper()
	cs, err := Contracts()
	if err != nil {
		t.Fatal(err)
	}
	mem := observationmem.NewMemory(nil)
	var rows []completeness.Stored
	for _, c := range cs {
		for _, k := range completeness.ExpectedKeys(c, completeness.ObservationDay(s.AsOf)) {
			if slices.Contains(s.Missing[k.Subject], string(k.Day)) {
				continue
			}
			rows = append(rows, completeness.Stored{Key: k, Source: fredSource, FetchedAt: time.Unix(1, 0), Status: completeness.StatusOK, Value: "1"})
		}
	}
	if err := mem.WriteRaw(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	return mem
}

func gapKeys(t *testing.T, mem *observationmem.Memory, asOf string) map[string][]string {
	t.Helper()
	cs, err := Contracts()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, c := range cs {
		stored, err := mem.View(context.Background(), c.Dataset, "", c.Expected.Start, completeness.ObservationDay(asOf))
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range completeness.Gaps(c, completeness.ObservationDay(asOf), stored) {
			out[g.Key.Subject] = append(out[g.Key.Subject], string(g.Key.Day))
		}
	}
	for _, d := range out {
		sort.Strings(d)
	}
	return out
}

// fredFake answers a plan with a valued point for every expected day of each series in the range.
type fredFake struct {
	plans []sources.FetchPlan
}

func (f *fredFake) Fetch(_ context.Context, p sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	f.plans = append(f.plans, p)
	cs, err := Contracts()
	if err != nil {
		return nil, err
	}
	var out []contracts.SeriesPoint
	for _, c := range cs {
		for _, k := range completeness.ExpectedKeys(c, completeness.ObservationDay(p.To)) {
			if k.Day < completeness.ObservationDay(p.From) || !slices.Contains(p.SeriesIDs, k.Subject) {
				continue
			}
			d, _ := time.Parse(dayLayout, string(k.Day))
			v := 2.5
			out = append(out, contracts.SeriesPoint{SeriesID: k.Subject, ObservationDate: types.SerializableDate{Time: d}, Status: "present", Value: &v, Source: "fred"})
		}
	}
	return out, nil
}

func TestExistingGapsRecognised(t *testing.T) {
	t.Parallel()
	snap := loadSnapshot(t)
	mem := seeded(t, snap)
	if got := gapKeys(t, mem, snap.AsOf); !equalGaps(got, snap.Missing) {
		t.Fatalf("gaps = %v, want %v", got, snap.Missing)
	}
	// The requests: one run per series gap, asked for the newest gap day of the series, fills every gap.
	src := &fredFake{}
	j, err := NewWithObservations(src, nil, mem, &fakeWriter{}, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	for id, days := range snap.Missing {
		newest := contracts.Day(days[len(days)-1])
		if res := j.Run(context.Background(), newest, keysOf(id)); res.Err != nil {
			t.Fatalf("%s: %v", id, res.Err)
		}
	}
	if got := gapKeys(t, mem, snap.AsOf); len(got) != 0 {
		t.Fatalf("gaps left after the requests = %v", got)
	}
}

func equalGaps(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if !slices.Equal(v, b[k]) {
			return false
		}
	}
	return true
}

func TestMonthlySeriesByPeriod(t *testing.T) {
	t.Parallel()
	snap := loadSnapshot(t)
	mem := seeded(t, snap)
	src := &fredFake{}
	j, err := NewWithObservations(src, nil, mem, &fakeWriter{}, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(context.Background(), "2026-12-02", keysOf("IRLTLT01JPM156N"))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(src.plans) != 1 || src.plans[0].From > "2026-08-01" {
		t.Fatalf("plans = %+v, want one fetch that reaches back to the oldest missing observation month 2026-08-01", src.plans)
	}
	rows, _ := mem.View(context.Background(), seriesDatasetID, "IRLTLT01JPM156N", "2026-08-01", "2026-10-01")
	if len(rows) != 3 {
		t.Fatalf("stored months = %d, want 3", len(rows))
	}
	for _, r := range rows {
		if r.Value != strconv.FormatFloat(2.5, 'g', -1, 64) || r.Status != completeness.StatusOK {
			t.Fatalf("row = %+v", r)
		}
	}
}

func TestAbsentDayCarriesEvidence(t *testing.T) {
	t.Parallel()
	mem := observationmem.NewMemory(nil)
	v := 4.0
	d, _ := time.Parse(dayLayout, "2026-11-30")
	src := &fixedSource{pts: []contracts.SeriesPoint{{SeriesID: "DGS10", ObservationDate: types.SerializableDate{Time: d}, Status: "present", Value: &v}}}
	j, _ := NewWithObservations(src, nil, mem, &fakeWriter{}, fakeClock{})
	j.Run(context.Background(), "2026-12-02", keysOf("DGS10"))
	rows, _ := mem.Raw(context.Background(), seriesDatasetID, "DGS10", "2026-12-01", "2026-12-02")
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, r := range rows {
		if r.Status != completeness.StatusSourceAbsent || r.Evidence == nil || !r.Evidence.Covers(r.Key.Day) {
			t.Fatalf("row = %+v", r)
		}
	}
}

type fixedSource struct{ pts []contracts.SeriesPoint }

func (f *fixedSource) Fetch(context.Context, sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	return f.pts, nil
}

func TestPlainSeriesFetchedFromOldestGap(t *testing.T) {
	t.Parallel()
	snap := snapshot{AsOf: "2026-12-02", Missing: map[string][]string{"DGS10": {"2026-11-10", "2026-11-11"}}}
	mem := seeded(t, snap)
	src := &fredFake{}
	j, _ := NewWithObservations(src, nil, mem, &fakeWriter{}, fakeClock{})
	j.Run(context.Background(), "2026-11-11", keysOf("DGS10"))
	if len(src.plans) != 1 || src.plans[0].From != "2026-11-10" {
		t.Fatalf("plans = %+v, want one fetch from the oldest gap day, not the run day only", src.plans)
	}
}
