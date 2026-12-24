package masterchange_test

import (
	"encoding/xml"
	"os"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/masterchange"
	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// rows reads one real information table of testdata.
func rows(t *testing.T, name string) []masterchangeapi.Row {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Rows []struct {
			Issuer     string `xml:"nameOfIssuer"`
			CUSIP      string `xml:"cusip"`
			Value      int64  `xml:"value"`
			Amount     int64  `xml:"shrsOrPrnAmt>sshPrnamt"`
			AmountType string `xml:"shrsOrPrnAmt>sshPrnamtType"`
			PutCall    string `xml:"putCall"`
		} `xml:"infoTable"`
	}
	if err := xml.Unmarshal(body, &table); err != nil {
		t.Fatal(err)
	}
	var out []masterchangeapi.Row
	for _, r := range table.Rows {
		out = append(out, masterchangeapi.Row{Issuer: r.Issuer, CUSIP: r.CUSIP, ValueUSD: r.Value,
			Amount: r.Amount, AmountType: r.AmountType, PutCall: r.PutCall})
	}
	return out
}

// sh is one plain share row.
func sh(issuer, cusip string, shares, value int64) masterchangeapi.Row {
	return masterchangeapi.Row{Issuer: issuer, CUSIP: cusip, Amount: shares, ValueUSD: value, AmountType: "SH"}
}

var accepted = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// original is a 13F-HR accepted at the base instant.
func original(r ...masterchangeapi.Row) masterchangeapi.Filing {
	return masterchangeapi.Filing{Accession: "a-1", Form: "13F-HR", AcceptedAt: accepted, Rows: r}
}

// amendment is a 13F-HR/A accepted days after the base instant.
func amendment(days int, kind string, r ...masterchangeapi.Row) masterchangeapi.Filing {
	return masterchangeapi.Filing{Accession: "a-2", Form: "13F-HR/A", AcceptedAt: accepted.AddDate(0, 0, days),
		AmendmentType: kind, Rows: r}
}

var periods = []contracts.Day{
	"2023-03-31", "2023-06-30", "2023-09-30", "2023-12-31", "2024-03-31", "2024-06-30", "2024-09-30", "2024-12-31",
	"2025-03-31", "2025-06-30", "2025-09-30", "2025-12-31", "2026-03-31", "2026-06-30", "2026-09-30",
}

// quarters makes consecutive quarters, one for each list of filings.
func quarters(filings ...[]masterchangeapi.Filing) []masterchangeapi.Quarter {
	var out []masterchangeapi.Quarter
	for i, f := range filings {
		out = append(out, masterchangeapi.Quarter{Period: periods[i], Filings: f})
	}
	return out
}

func one(r ...masterchangeapi.Row) []masterchangeapi.Filing {
	return []masterchangeapi.Filing{original(r...)}
}

func compute(t *testing.T, in masterchangeapi.Input) masterchangeapi.Result {
	t.Helper()
	got, err := masterchange.Compute(in, masterchange.DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Quarters) != len(in.Quarters) {
		t.Fatalf("quarters: got %d, want %d", len(got.Quarters), len(in.Quarters))
	}
	return got
}

// change finds the change of a company.
func change(t *testing.T, q masterchangeapi.QuarterResult, key string) masterchangeapi.Change {
	t.Helper()
	for _, c := range q.Changes {
		if c.Key == key {
			return c
		}
	}
	t.Fatalf("no change %q in %+v", key, q.Changes)
	return masterchangeapi.Change{}
}

// want is the visible result of one change.
type want struct {
	key    string
	action masterchangeapi.Action
	t      string
	reason masterchangeapi.Reason
}

func checkChanges(t *testing.T, q masterchangeapi.QuarterResult, wants ...want) {
	t.Helper()
	for _, w := range wants {
		c := change(t, q, w.key)
		if c.Action != w.action || c.T != w.t || c.Reason != w.reason {
			t.Errorf("%s: got %s %s %q, want %s %s %q", w.key, c.Action, c.T, c.Reason, w.action, w.t, w.reason)
		}
	}
}
