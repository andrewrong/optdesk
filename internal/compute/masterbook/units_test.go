package masterbook_test

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterbook"
	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// sample reads the filings of a tab-separated extract of the rd views, in the order of their first row. The extract
// has no form column, so every filing is a 13F-HR.
func sample(t *testing.T, name string) []masterbook.Filing {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	r := csv.NewReader(file)
	r.Comma = '\t'
	records, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	number := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	var out []masterbook.Filing
	// cik, manager_name, accession, period, row_no, issuer, cusip, value_usd, amount, amount_type, put_call
	for _, c := range records[1:] {
		if len(out) == 0 || out[len(out)-1].Accession != c[2] {
			out = append(out, filing(c[0], c[2], contracts.Day(c[3]), c[1]))
		}
		out[len(out)-1].Rows = append(out[len(out)-1].Rows, masterbook.Row{Issuer: c[5],
			CUSIP: c[6], ValueUSD: number(c[7]), Amount: number(c[8]), AmountType: c[9], PutCall: c[10]})
	}
	return out
}

// valueOf is the value of the holding of the CUSIP in the quarter.
func valueOf(t *testing.T, q masterbook.Quarter, cusip string) int64 {
	t.Helper()
	if q.Result != nil {
		for _, h := range q.Result.Holdings {
			if h.CUSIP == cusip {
				return h.ValueUSD
			}
		}
	}
	t.Fatalf("no holding %s in %+v", cusip, q)
	return 0
}

// covers: A1
func TestMasterBookScalesThousands(t *testing.T) {
	t.Parallel()
	books := build(t, only(t, "duquesne"), "2026-12-25", sample(t, "duquesne-2026q3.txt")...)
	q := quarter(t, books, "2026-09-30")
	// The share row of Amazon; the call row does not count in a holding.
	if got := valueOf(t, q, "023135106"); got != 192493000 {
		t.Errorf("Amazon = %d, want 192493000", got)
	}
	// The eleven share rows, in dollars.
	if q.Result.V != 528460000 {
		t.Errorf("V = %d, want 528460000", q.Result.V)
	}
}

// covers: A3
// Himalaya filed 2024Q1 in thousands and 2024Q2 in dollars; the Bank of America shares did not change.
func TestMasterBookUnitChangeBetweenQuarters(t *testing.T) {
	t.Parallel()
	books := build(t, only(t, "himalaya"), "2026-12-25", sample(t, "himalaya-2024q1q2.txt")...)
	before := quarter(t, books, "2024-03-31")
	if got := valueOf(t, before, "060505104"); got != 685637000 {
		t.Errorf("Bank of America 2024Q1 = %d, want 685637000", got)
	}
	q := quarter(t, books, "2024-06-30")
	if got := valueOf(t, q, "060505104"); got != 719086659 {
		t.Errorf("Bank of America 2024Q2 = %d, want 719086659", got)
	}
	for _, c := range q.Result.Changes {
		if c.Key == "060505" {
			if c.Action != masterchangeapi.ActionUnchanged || c.Reason != "" {
				t.Errorf("Bank of America = %+v, want unchanged and no split", c)
			}
			return
		}
	}
	t.Errorf("no Bank of America change in %+v", q.Result.Changes)
}

// A filing in dollars keeps its values, the amendment of one row too.
func TestMasterBookKeepsDollars(t *testing.T) {
	t.Parallel()
	filings := sample(t, "pershing-2024q4.txt")
	filings[1].Form, filings[1].AmendmentType = "13F-HR/A", "NEW HOLDINGS"
	filings[1].AcceptedAt = filings[0].AcceptedAt.AddDate(0, 0, 1)
	books := build(t, only(t, "pershing"), "2026-12-25", filings...)
	q := quarter(t, books, "2024-12-31")
	for cusip, want := range map[string]int64{"02079K107": 1437361516, "42806J700": 46533105} {
		if got := valueOf(t, q, cusip); got != want {
			t.Errorf("%s = %d, want %d", cusip, got, want)
		}
	}
}

// covers: A4
// An amendment of fewer than 3 rows of shares takes the unit of the filing of the quarter that has 3 or more, whatever
// its own prices say.
func TestMasterBookSmallAmendmentFollowsUnit(t *testing.T) {
	t.Parallel()
	const name = "AKRE CAPITAL MANAGEMENT LLC"
	for _, tc := range []struct {
		title        string
		values       [3]int64 // of 1000 shares each in the original
		added, wantV int64    // of 1000 shares in the amendment
	}{
		// 3500 thousand for 1000 shares is a price of 3500 dollars.
		{"thousands", [3]int64{100, 200, 300}, 3500, 4100000},
		// 500 dollars for 1000 shares is a price of half a dollar.
		{"dollars", [3]int64{10000, 20000, 30000}, 500, 60500},
	} {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()
			original := filing("1112520", "hr", "2026-09-30", name, sh("000000001", 1000, tc.values[0]),
				sh("000000002", 1000, tc.values[1]), sh("000000003", 1000, tc.values[2]))
			amendment := filing("1112520", "add", "2026-09-30", name, sh("000000004", 1000, tc.added))
			amendment.Form, amendment.AmendmentType = "13F-HR/A", "NEW HOLDINGS"
			amendment.AcceptedAt = original.AcceptedAt.AddDate(0, 0, 1)
			books := build(t, only(t, "akre"), "2026-12-25", original, amendment)
			if q := quarter(t, books, "2026-09-30"); q.Result == nil || q.Result.V != tc.wantV {
				t.Errorf("%+v result %+v, want V=%d", q, q.Result, tc.wantV)
			}
		})
	}
}

// A filing without a row of shares and with none to follow is in dollars.
func TestMasterBookNoShareRowsKeepsDollars(t *testing.T) {
	t.Parallel()
	row := sh("000000001", 1000, 5)
	row.AmountType = "PRN"
	f := filing("1112520", "hr", "2026-09-30", "AKRE CAPITAL MANAGEMENT LLC", row,
		sh("000000002", 0, 0)) // no shares, so no price
	books := build(t, only(t, "akre"), "2026-12-25", f)
	if q := quarter(t, books, "2026-09-30"); q.Status != masterbook.StatusFiled || q.ScaledAccessions != nil {
		t.Errorf("%+v, want filed and nothing turned into dollars", q)
	}
}

// covers: A6
func TestMasterBookListsScaledFilings(t *testing.T) {
	t.Parallel()
	books := build(t, only(t, "himalaya"), "2026-12-25", sample(t, "himalaya-2024q1q2.txt")...)
	for period, want := range map[contracts.Day][]string{
		"2023-12-31": nil, // no filing
		"2024-03-31": {"0001709323-24-000004"},
		"2024-06-30": nil,
	} {
		if q := quarter(t, books, period); !slices.Equal(q.ScaledAccessions, want) {
			t.Errorf("%s scaled %v, want %v", period, q.ScaledAccessions, want)
		}
	}
}
