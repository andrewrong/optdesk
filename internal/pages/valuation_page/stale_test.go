package valuation_page

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// fakeFilings answers the filed days it holds, for the subjects asked.
type fakeFilings struct {
	days map[string]contracts.Day
	err  error
}

func (f fakeFilings) LatestQuarterFiled(_ context.Context, source string, subjects []string, cutoff contracts.Day) (map[string]contracts.Day, error) {
	out := map[string]contracts.Day{}
	for s, d := range f.days {
		if source == "sec" && slices.Contains(subjects, s) && d <= cutoff {
			out[s] = d
		}
	}
	return out, f.err
}

// staleInput is one valued company per key, its version date 2026-10-01, on the list with the issuer given.
func staleInput(issuers map[string]string, filed map[string]contracts.Day) Input {
	in := baseInput(newFake())
	in.State.Entries = nil
	for _, key := range []string{"US:AAA", "US:BBB", "US:CCC", "JP:DDD"} {
		issuer, ok := issuers[key]
		if !ok {
			continue
		}
		e := entryWith(key, key[3:], "US", "100", "3")
		e.Current.VersionDate = "2026-10-01"
		in.State.Entries = append(in.State.Entries, e)
		in.Underlying = append(in.Underlying, underlying.Row{Key: key, Symbol: key[3:], Market: key[:2], Issuer: issuer})
	}
	in.Filings = fakeFilings{days: filed}
	return in
}

// staleNotes are the stale_note texts of the table rows and of the company view of each, and the table document.
func staleNotes(t *testing.T, in Input) (table, company map[string]string, doc map[string]any) {
	t.Helper()
	b, err := BuildTable(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	doc = validate(t, b)
	table, company = map[string]string{}, map[string]string{}
	for _, r := range rowsOf(doc) {
		key := r["company_key"].(string)
		table[key], _ = r["stale_note"].(string)
		in.Company = key
		b, err = BuildCompany(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		company[key], _ = validate(t, b)["current"].(map[string]any)["stale_note"].(string)
	}
	return table, company, doc
}

// covers: A1
func TestValuationStaleAfterFiling(t *testing.T) {
	t.Parallel()
	table, company, _ := staleNotes(t, staleInput(map[string]string{"US:AAA": "cik:0000000001"},
		map[string]contracts.Day{"cik:0000000001": "2026-10-12"}))
	const want = "10-12 财报后未复核"
	if table["US:AAA"] != want || company["US:AAA"] != want {
		t.Errorf("table %q, company %q, want %q", table["US:AAA"], company["US:AAA"], want)
	}
}

// covers: A2
func TestValuationFilingWithinGraceNotStale(t *testing.T) {
	t.Parallel()
	for name, filed := range map[string]contracts.Day{
		"ten days after": "2026-10-11", "three days after": "2026-10-04", "before the valuation": "2026-08-01",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			table, company, _ := staleNotes(t, staleInput(map[string]string{"US:AAA": "cik:0000000001"},
				map[string]contracts.Day{"cik:0000000001": filed}))
			if table["US:AAA"] != "" || company["US:AAA"] != "" {
				t.Errorf("table %q, company %q, want no mark", table["US:AAA"], company["US:AAA"])
			}
		})
	}
}

// covers: A3
func TestValuationNoFilingUnknown(t *testing.T) {
	t.Parallel()
	// no CIK (a Japanese name), a CIK with no 10-Q or 10-K (a 20-F filer), and no CIK on the list
	table, company, _ := staleNotes(t, staleInput(
		map[string]string{"JP:DDD": "edinet:E00001", "US:BBB": "cik:0000000002", "US:CCC": ""},
		map[string]contracts.Day{"cik:0000000009": "2026-11-01"}))
	for _, key := range []string{"JP:DDD", "US:BBB", "US:CCC"} {
		if table[key] != "无法判断是否过期" || company[key] != "无法判断是否过期" {
			t.Errorf("%s: table %q, company %q", key, table[key], company[key])
		}
	}
}

// covers: A4
func TestValuationStaleCount(t *testing.T) {
	t.Parallel()
	_, _, doc := staleNotes(t, staleInput(
		map[string]string{"US:AAA": "cik:0000000001", "US:BBB": "cik:0000000002", "US:CCC": "cik:0000000003", "JP:DDD": "edinet:E00001"},
		map[string]contracts.Day{"cik:0000000001": "2026-10-12", "cik:0000000002": "2026-11-01", "cik:0000000003": "2026-10-02"}))
	if doc["stale_count"] != float64(2) {
		t.Errorf("stale_count = %v, want 2", doc["stale_count"])
	}
}

// A failed read shows the valuations with a gap and no mark.
func TestValuationStaleReadFailure(t *testing.T) {
	t.Parallel()
	in := staleInput(map[string]string{"US:AAA": "cik:0000000001"}, nil)
	in.Filings = fakeFilings{err: errors.New("read refused")}
	table, company, doc := staleNotes(t, in)
	if table["US:AAA"] != "" || company["US:AAA"] != "" {
		t.Errorf("table %q, company %q, want no mark when the read failed", table["US:AAA"], company["US:AAA"])
	}
	if rowsOf(doc)[0]["v"] != "100" {
		t.Errorf("row = %v, want the valuation shown", rowsOf(doc)[0])
	}
	gaps := doc["gaps"].([]any)
	if len(gaps) != 1 || gaps[0].(map[string]any)["reason"] != "filings_unavailable" {
		t.Errorf("gaps = %v, want filings_unavailable", gaps)
	}
}
