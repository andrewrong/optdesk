package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/seriesdef"
	"github.com/atombender/go-jsonschema/pkg/types"
)

func init() { register("series-import", seriesImport) }

const (
	importMinOverlap = 250
	importTolerance  = 0.0001
	importMaxShown   = 5
)

// importRow is one line of the import file.
type importRow struct {
	day time.Time
	val float64
}

// seriesImport checks a local file of "day<Tab>value" lines against the stored points of one series and, with
// --apply, writes the days the store does not have. Every refusal leaves the store unwritten.
func seriesImport(a *app, args []string) error {
	fs := flag.NewFlagSet("series-import", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	id := fs.String("series", "", "series id (required)")
	file := fs.String("file", "", "file of day<Tab>value lines (required)")
	apply := fs.Bool("apply", false, "write the missing days (default: check only)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" || *file == "" {
		return fmt.Errorf("--series and --file are required")
	}
	if a.profile.Name == "demo" {
		return fmt.Errorf("series-import needs a real profile; the demo profile opens no store")
	}
	rows, sum, err := readImportFile(*file)
	if err != nil {
		return err
	}
	env, err := a.envFile()
	if err != nil {
		return err
	}
	dsn := env[store.DSNEnvSeriesFred]
	if dsn == "" {
		return fmt.Errorf("%s is missing in .env", store.DSNEnvSeriesFred)
	}
	ctx := context.Background()
	ser, err := a.deps.openSeries(ctx, dsn)
	if err != nil {
		return causefDSN(err, dsn, "open series store with %s failed", store.DSNEnvSeriesFred)
	}
	defer func() { _ = ser.Close() }()
	first, last := rows[0].day, rows[len(rows)-1].day
	stored, err := ser.SeriesPoints(ctx, *id, "0001-01-01", "9999-12-31")
	if err != nil {
		return causefDSN(err, dsn, "read series %s failed", *id)
	}
	if len(stored) == 0 {
		return fmt.Errorf("series %s is not in the store", *id)
	}
	fmt.Fprintf(a.stdout, "file lines %d, range %s .. %s\n", len(rows), dayText(first), dayText(last))
	missing, err := checkImport(a.stdout, rows, stored)
	if err != nil {
		return err
	}
	if !*apply {
		_, err = fmt.Fprintf(a.stdout, "would write %d rows\n", len(missing))
		return err
	}
	fill, ok := ser.(seriesdef.SeriesFiller)
	if !ok {
		return errors.New("the series store has no FillSeriesPoints method")
	}
	pts := importPoints(*id, missing, sum, stored, a.deps.newClock().Now())
	got, err := fill.FillSeriesPoints(ctx, pts, "series-import")
	if err != nil {
		return causefDSN(err, dsn, "write series %s failed", *id)
	}
	_, err = fmt.Fprintf(a.stdout, "wrote %d rows\n", got.Written)
	return err
}

func dayText(t time.Time) string { return t.Format(dayLayout) }

// readImportFile parses the file and returns its rows in file order and the SHA-256 (hex) of its bytes.
func readImportFile(path string) ([]importRow, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", fmt.Errorf("open import file: %w", err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	sc := bufio.NewScanner(io.TeeReader(f, h))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	var rows []importRow
	seen := map[string]bool{}
	for n := 1; sc.Scan(); n++ {
		r, err := parseImportLine(sc.Text())
		if err != nil {
			return nil, "", fmt.Errorf("line %d: %w", n, err)
		}
		if seen[dayText(r.day)] {
			return nil, "", fmt.Errorf("line %d: duplicate day %s", n, dayText(r.day))
		}
		seen[dayText(r.day)] = true
		rows = append(rows, r)
	}
	if err := sc.Err(); err != nil {
		return nil, "", fmt.Errorf("read import file: %w", err)
	}
	if len(rows) == 0 {
		return nil, "", errors.New("import file is empty")
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].day.Before(rows[j].day) })
	return rows, hex.EncodeToString(h.Sum(nil)), nil
}

func parseImportLine(line string) (importRow, error) {
	d, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "\t")
	if !ok {
		return importRow{}, errors.New("want day<Tab>value")
	}
	day, err := time.Parse(dayLayout, d)
	if err != nil {
		return importRow{}, fmt.Errorf("day %q is not YYYY-MM-DD", d)
	}
	val, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return importRow{}, fmt.Errorf("value %q is not a finite number", v)
	}
	if val == -1 {
		return importRow{}, errors.New("value -1 is a sentinel")
	}
	return importRow{day: day, val: val}, nil
}

// checkImport compares the overlap with the stored present points, prints it and returns the rows the store lacks.
// A refusal is an error; nothing is written here.
func checkImport(w io.Writer, rows []importRow, stored []contracts.SeriesPoint) ([]importRow, error) {
	have := map[string]float64{}
	for _, p := range stored {
		if p.Status == "present" && p.Value != nil {
			have[dayText(p.ObservationDate.Time)] = *p.Value
		}
	}
	var missing []importRow
	var diff []string
	overlap := 0
	for _, r := range rows {
		v, ok := have[dayText(r.day)]
		if !ok {
			missing = append(missing, r)
			continue
		}
		overlap++
		if math.Abs(v-r.val) > importTolerance {
			diff = append(diff, dayText(r.day))
		}
	}
	shown := diff
	if len(shown) > importMaxShown {
		shown = shown[:importMaxShown]
	}
	fmt.Fprintf(w, "overlap %d days, different %d days", overlap, len(diff))
	if len(shown) > 0 {
		fmt.Fprintf(w, ": %s", strings.Join(shown, " "))
	}
	fmt.Fprintln(w)
	if overlap < importMinOverlap || len(diff) > 0 {
		return nil, fmt.Errorf("refused: overlap %d days (need %d), different %d days; nothing written",
			overlap, importMinOverlap, len(diff))
	}
	return missing, nil
}

// importPoints builds the points to write; the unit is the one the series already has.
func importPoints(id string, rows []importRow, sum string, stored []contracts.SeriesPoint, now time.Time) []contracts.SeriesPoint {
	unit, cur := stored[0].Unit, stored[0].Currency
	for _, p := range stored {
		if p.Status == "present" {
			unit, cur = p.Unit, p.Currency
			break
		}
	}
	now = now.UTC()
	out := make([]contracts.SeriesPoint, 0, len(rows))
	for _, r := range rows {
		v := r.val
		d := types.SerializableDate{Time: r.day}
		out = append(out, contracts.SeriesPoint{SeriesID: id, ObservationDate: d, RealtimeStart: d, RealtimeEnd: d,
			Value: &v, Status: "present", Unit: unit, Currency: cur, PublishedAt: now, Source: "fred",
			SourceRevision: "import:" + sum[:12]})
	}
	return out
}
