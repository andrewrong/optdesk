package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/seriesdef"
	"github.com/atombender/go-jsonschema/pkg/types"
)

const impSeries = "FAKESPREAD"

var impStart = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

func impDay(i int) string  { return impStart.AddDate(0, 0, i).Format("2006-01-02") }
func impVal(i int) float64 { return 2 + float64(i%50)/100 }

// impStore keeps present points in memory; Fill writes only a missing day.
type impStore struct {
	pts   map[string]contracts.SeriesPoint
	fills []contracts.SeriesPoint
	by    string
}

func newImpStore(from, to int) *impStore {
	s := &impStore{pts: map[string]contracts.SeriesPoint{}}
	for i := from; i < to; i++ {
		v := impVal(i)
		d := impStart.AddDate(0, 0, i)
		s.pts[impDay(i)] = contracts.SeriesPoint{SeriesID: impSeries, ObservationDate: types.SerializableDate{Time: d},
			Value: &v, Status: "present", Unit: "percent", Source: "fred", SourceRevision: "orig"}
	}
	return s
}

func (s *impStore) SeriesPoints(_ context.Context, id string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	var out []contracts.SeriesPoint
	for d, p := range s.pts {
		if id == impSeries && d >= string(from) && d <= string(to) {
			out = append(out, p)
		}
	}
	return out, nil
}
func (s *impStore) InsertSeriesPoints(context.Context, []contracts.SeriesPoint) error {
	panic("series-import must use FillSeriesPoints")
}
func (s *impStore) Close() error { return nil }
func (s *impStore) FillSeriesPoints(_ context.Context, rows []contracts.SeriesPoint, by string) (seriesdef.WriteCount, error) {
	var c seriesdef.WriteCount
	s.by = by
	for _, r := range rows {
		d := r.ObservationDate.Format("2006-01-02")
		if _, ok := s.pts[d]; ok {
			c.Unchanged++
			continue
		}
		s.pts[d] = r
		s.fills = append(s.fills, r)
		c.Written++
	}
	return c, nil
}

func impFile(t *testing.T, lines []string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in.tsv")
	body := strings.Join(lines, "\n")
	if body != "" {
		body += "\n"
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func impLines(from, to int) []string {
	var l []string
	for i := from; i < to; i++ {
		l = append(l, fmt.Sprintf("%s\t%.2f", impDay(i), impVal(i)))
	}
	return l
}

func impRun(t *testing.T, st *impStore, args ...string) (string, error) {
	t.Helper()
	run, ok := commands["series-import"]
	if !ok {
		t.Fatal("ot series-import is not registered")
	}
	a, _ := testApp(t, store.DSNEnvSeriesFred+"=postgres://secret@h/d\n")
	var out bytes.Buffer
	a.stdout = &out
	a.deps.openSeries = func(context.Context, string) (store.SeriesStore, error) { return st, nil }
	err := run(a, args)
	text := out.String()
	if err != nil {
		text += err.Error()
	}
	return text, err
}

func TestSeriesImportWritesOnlyMissingDays(t *testing.T) {
	t.Parallel()
	// covers: A1
	st := newImpStore(100, 400) // 300 stored days
	f := impFile(t, impLines(0, 400))
	out, err := impRun(t, st, "--series", impSeries, "--file", f, "--apply")
	if err != nil {
		t.Fatal(err, out)
	}
	if len(st.fills) != 100 || len(st.pts) != 400 {
		t.Fatalf("wrote %d rows, store has %d", len(st.fills), len(st.pts))
	}
	for _, p := range st.fills {
		if p.Source != "fred" || p.Unit != "percent" || !strings.HasPrefix(p.SourceRevision, "import:") ||
			len(p.SourceRevision) != len("import:")+12 || !p.RealtimeStart.Equal(p.ObservationDate.Time) ||
			!p.RealtimeEnd.Equal(p.ObservationDate.Time) {
			t.Fatalf("bad point %+v", p)
		}
	}
	if st.by != "series-import" {
		t.Fatalf("written_by %q", st.by)
	}
	for _, want := range []string{"overlap 300", "wrote 100", impDay(0), impDay(399)} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secret") {
		t.Errorf("output holds the DSN:\n%s", out)
	}
}

func TestSeriesImportDryRunWritesNothing(t *testing.T) {
	t.Parallel()
	// covers: A2
	st := newImpStore(100, 400)
	out, err := impRun(t, st, "--series", impSeries, "--file", impFile(t, impLines(0, 400)))
	if err != nil {
		t.Fatal(err, out)
	}
	if len(st.fills) != 0 || len(st.pts) != 300 || st.by != "" {
		t.Fatalf("dry run wrote: %d fills, %d points", len(st.fills), len(st.pts))
	}
	if !strings.Contains(out, "would write 100") {
		t.Errorf("count missing:\n%s", out)
	}
}

func TestSeriesImportRefusesMismatch(t *testing.T) {
	t.Parallel()
	// covers: A3
	lines := impLines(0, 400)
	lines[150] = impDay(150) + "\t9.99"
	lines[151] = impDay(151) + "\t" + fmt.Sprintf("%.5f", impVal(151)+0.00005) // within tolerance
	cases := map[string]struct {
		st    *impStore
		lines []string
		want  string
	}{
		"differs": {newImpStore(100, 400), lines, impDay(150)},
		"short":   {newImpStore(100, 349), impLines(0, 400), "249"},
		"unknown": {&impStore{pts: map[string]contracts.SeriesPoint{}}, impLines(0, 400), "not in the store"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, err := impRun(t, c.st, "--series", impSeries, "--file", impFile(t, c.lines), "--apply")
			if err == nil {
				t.Fatalf("no refusal:\n%s", out)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("%q missing:\n%s", c.want, out)
			}
			if len(c.st.fills) != 0 {
				t.Errorf("wrote %d rows", len(c.st.fills))
			}
		})
	}
}

func TestSeriesImportRefusesBadFile(t *testing.T) {
	t.Parallel()
	// covers: A4
	base := impLines(0, 3)
	cases := map[string]struct {
		lines []string
		want  string
	}{
		"empty":     {nil, "empty"},
		"duplicate": {[]string{base[0], base[1], base[1]}, "line 3"},
		"date":      {[]string{base[0], "2024-02-30\t1.5"}, "line 2"},
		"nan":       {[]string{base[0], base[1], impDay(9) + "\tNaN"}, "line 3"},
		"inf":       {[]string{impDay(9) + "\t+Inf"}, "line 1"},
		"minus-one": {[]string{base[0], impDay(9) + "\t-1"}, "line 2"},
		"text":      {[]string{impDay(9) + "\tabc"}, "line 1"},
		"no-tab":    {[]string{impDay(9) + " 1.5"}, "line 1"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := newImpStore(0, 400)
			out, err := impRun(t, st, "--series", impSeries, "--file", impFile(t, c.lines), "--apply")
			if err == nil {
				t.Fatalf("no refusal:\n%s", out)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("%q missing:\n%s", c.want, out)
			}
			if len(st.fills) != 0 {
				t.Errorf("wrote %d rows", len(st.fills))
			}
		})
	}
}

func TestSeriesImportSecondApplyWritesNothing(t *testing.T) {
	t.Parallel()
	st := newImpStore(100, 400)
	f := impFile(t, impLines(0, 400))
	for range 2 {
		if out, err := impRun(t, st, "--series", impSeries, "--file", f, "--apply"); err != nil {
			t.Fatal(err, out)
		}
	}
	out, err := impRun(t, st, "--series", impSeries, "--file", f, "--apply")
	if err != nil || !strings.Contains(out, "wrote 0") || len(st.fills) != 100 {
		t.Fatalf("second apply: %v %d\n%s", err, len(st.fills), out)
	}
	if st.pts[impDay(200)].SourceRevision != "orig" {
		t.Fatal("an existing point changed")
	}
}
