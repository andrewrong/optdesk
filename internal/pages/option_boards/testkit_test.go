package option_boards

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

var testZone = time.FixedZone("+08", 8*3600)

// The stored issuer texts of the watch list; the display names are the tickers of nameFake.
const (
	issuerApple = "cik:0000320193"
	issuerMsft  = "cik:0000789019"
)

const buildDay = contracts.Day("2026-11-10")

// buildAt is 09:30 on the build day in the owner zone, given in UTC.
var buildAt = time.Date(2026, 11, 10, 1, 30, 0, 0, time.UTC)

// row builds a stored short put; tests change the fields they care about.
func candRow(id int, issuer string, under int, status string) store.Candidate {
	return store.Candidate{
		SessionDay: buildDay, Kind: "short_put", InstrumentID: id, Issuer: issuer, UnderlyingID: under,
		Expiry: "2026-11-13", DTE: 3, Right: "put", Strike: "62", Multiplier: 100, BidEod: "1.20", Ask: new("1.30"),
		Spot: new("67.5"), BreakEven: "60.80", AnnualizedYield: new("0.123456"), Delta: new("-0.15"), Iv: new("0.38"),
		Status: status, Gates: `[{"gate":"events","status":"pass"}]`, Marks: "[]", Fits: "{}",
		NextEarnings: new(contracts.Day("2026-12-01")), EarningsState: "listed",
		ComputedAt: time.Date(2026, 11, 10, 0, 40, 0, 0, time.UTC),
	}
}

func okRow(id int, issuer string, under, rank, inU int) store.Candidate {
	c := candRow(id, issuer, under, "ok")
	c.Rank, c.RankInUnderlying = new(rank), new(inU)
	return c
}

// fixtureRows are ok, blocked and unknown rows of two companies and one row without ask.
func fixtureRows() []store.Candidate {
	a1 := okRow(11, issuerApple, 1, 1, 1)
	a2 := okRow(12, issuerApple, 1, 2, 2)
	a2.Expiry, a2.DTE, a2.Strike, a2.BidEod, a2.Ask, a2.Delta = "2026-11-20", 10, "60", "0.95", new("1.05"), new("-0.1")
	b1 := okRow(21, issuerMsft, 2, 3, 1)
	b1.Strike, b1.Spot, b1.BidEod, b1.Ask = "30.5", new("33"), "0.40", new("0.44")
	b1.Marks, b1.EarningsState, b1.NextEarnings = `["earnings_unconfirmed"]`, "absent", nil
	b2 := candRow(22, issuerMsft, 2, "blocked")
	b2.Gates, b2.Strike, b2.BidEod, b2.Ask = `[{"gate":"events","status":"block","reason":"earnings_in_term"}]`, "31", "0.50", new("0.60")
	b3 := candRow(23, issuerMsft, 2, "unknown")
	b3.Gates = `[{"gate":"quote","status":"unknown","reason":"no_ask"}]`
	b3.Ask, b3.EarningsState, b3.NextEarnings, b3.Delta, b3.Strike = nil, "unknown", nil, nil, "29"
	return []store.Candidate{a1, a2, b1, b2, b3}
}

func fixtureEod() *countingEod {
	return &countingEod{rows: map[int64][]contracts.OptionEod{
		1: {{InstrumentID: 11, SessionDay: sdate("2026-11-09"), CaptureID: "a", Volume: new(float64(1240)), OpenInterest: new(float64(5310))}},
		2: {{InstrumentID: 21, SessionDay: sdate("2026-11-09"), CaptureID: "a", Volume: new(float64(10))}},
	}}
}

func decodeMap(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func goldenCheck(t *testing.T, name string, got []byte) {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Indent(&buf, got, "", "  "); err != nil {
		t.Fatal(err)
	}
	buf.WriteByte('\n')
	path := "testdata/" + name + ".golden.json"
	if *updateGolden {
		if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, buf.Bytes()) {
		t.Errorf("%s differs from the golden file:\n%s", name, buf.String())
	}
}
