package masterbook_test

import (
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/masterbook"
	"github.com/andrewrong/optdesk/internal/compute/masterchange"
	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
	"github.com/andrewrong/optdesk/internal/compute/masterroster"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// roster is the real embedded list.
func roster(t *testing.T) []masterbook.Manager {
	t.Helper()
	list, err := masterroster.Roster()
	if err != nil {
		t.Fatal(err)
	}
	var out []masterbook.Manager
	for _, m := range list {
		b := masterbook.Manager{Slug: m.Slug, ExcludedCUSIPs: m.ExcludedCUSIPs}
		for _, l := range m.Chain {
			b.Chain = append(b.Chain, masterbook.Link(l))
		}
		out = append(out, b)
	}
	return out
}

// only is the manager of the real list with the slug.
func only(t *testing.T, slug string) []masterbook.Manager {
	t.Helper()
	all := roster(t)
	i := slices.IndexFunc(all, func(m masterbook.Manager) bool { return m.Slug == slug })
	return all[i : i+1]
}

func sh(cusip string, shares, value int64, others ...int) masterbook.Row {
	return masterbook.Row{Issuer: "ISSUER " + cusip, CUSIP: cusip, Amount: shares,
		ValueUSD: value, AmountType: "SH", OtherManagers: others}
}

// filing is a 13F-HR.
func filing(cik, accession string, period contracts.Day, name string, rows ...masterbook.Row) masterbook.Filing {
	return masterbook.Filing{CIK: cik, Accession: accession, Form: "13F-HR", Period: period, ManagerName: name,
		AcceptedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Rows: rows}
}

func build(t *testing.T, managers []masterbook.Manager, today contracts.Day, filings ...masterbook.Filing) []masterbook.Book {
	t.Helper()
	books, err := masterbook.Build(masterbook.Input{Managers: managers, Filings: filings, Today: today},
		masterchange.DefaultParams(), masterchange.Compute)
	if err != nil {
		t.Fatal(err)
	}
	return books
}

// quarter is the quarter of the period of the first book.
func quarter(t *testing.T, books []masterbook.Book, period contracts.Day) masterbook.Quarter {
	t.Helper()
	if len(books) > 0 {
		for _, q := range books[0].Quarters {
			if q.Period == period {
				return q
			}
		}
	}
	t.Fatalf("no quarter %s in %+v", period, books)
	return masterbook.Quarter{}
}

func periodsOf(b masterbook.Book) []contracts.Day {
	var out []contracts.Day
	for _, q := range b.Quarters {
		out = append(out, q.Period)
	}
	return out
}

// covers: A5
func TestMasterBookCoversRoster(t *testing.T) {
	t.Parallel()
	managers := roster(t)
	books := build(t, managers, "2026-12-25",
		filing("1067983", "b-1", "2026-09-30", "BERKSHIRE HATHAWAY INC", sh("037833100", 10, 100)))
	if len(books) != 16 {
		t.Fatalf("%d books, want 16", len(books))
	}
	want := []contracts.Day{"2023-12-31", "2024-03-31", "2024-06-30", "2024-09-30", "2024-12-31", "2025-03-31",
		"2025-06-30", "2025-09-30", "2025-12-31", "2026-03-31", "2026-06-30", "2026-09-30"}
	for i, b := range books {
		if b.Slug != managers[i].Slug || !slices.Equal(periodsOf(b), want) {
			t.Errorf("book %d = %s %v", i, b.Slug, periodsOf(b))
		}
	}
	q := quarter(t, books, "2026-09-30")
	if q.Status != masterbook.StatusFiled || q.CIK != "1067983" || !slices.Equal(q.Accessions, []string{"b-1"}) ||
		q.Result == nil || q.Result.V != 100 {
		t.Errorf("2026Q3 of berkshire = %+v", q)
	}
}

// covers: A1
func TestMasterBookFollowsChain(t *testing.T) {
	t.Parallel()
	books := build(t, only(t, "pershing"), "2026-12-25",
		filing("1336528", "old-q1", "2026-03-31", "Pershing Square Capital Management, L.P.", sh("023135106", 10, 100)),
		// The old filer and the new one both filed 2026Q2; the list gives it to the new one.
		filing("1336528", "old-q2", "2026-06-30", "Pershing Square Capital Management, L.P.", sh("023135106", 99, 990)),
		filing("2026053", "new-q2", "2026-06-30", "Pershing Square Inc.", sh("023135106", 20, 200)),
		filing("2026053", "new-q3", "2026-09-30", "Pershing Square Inc.", sh("023135106", 30, 300)))
	for _, tc := range []struct {
		period    contracts.Day
		cik       string
		accession string
		status    masterchangeapi.Status
		v         int64
	}{
		{"2026-03-31", "1336528", "old-q1", masterchangeapi.StatusNotComparable, 100},
		{"2026-06-30", "2026053", "new-q2", masterchangeapi.StatusNotComparable, 200},
		{"2026-09-30", "2026053", "new-q3", masterchangeapi.StatusOK, 300},
	} {
		q := quarter(t, books, tc.period)
		if q.CIK != tc.cik || !slices.Equal(q.Accessions, []string{tc.accession}) || q.Result == nil ||
			q.Result.Status != tc.status || q.Result.V != tc.v {
			t.Errorf("%s = %+v result %+v, want %+v", tc.period, q, q.Result, tc)
		}
	}
}

// covers: A3
func TestMasterBookMissingQuarter(t *testing.T) {
	t.Parallel()
	const name = "AKRE CAPITAL MANAGEMENT LLC"
	supplement := filing("1112520", "add-q4", "2025-12-31", name, sh("037833100", 1, 10))
	supplement.Form, supplement.AmendmentType = "13F-HR/A", "NEW HOLDINGS"
	books := build(t, only(t, "akre"), "2026-12-25",
		filing("1112520", "q1", "2026-03-31", name, sh("037833100", 10, 100)),
		filing("1112520", "q3", "2026-09-30", name, sh("037833100", 10, 100)),
		supplement) // an addition without a list is no list
	for _, period := range []contracts.Day{"2025-12-31", "2026-06-30"} {
		if q := quarter(t, books, period); q.Status != masterbook.StatusMissing || q.Result != nil {
			t.Errorf("%s = %+v result %+v, want missing without a result", period, q, q.Result)
		}
	}
	q := quarter(t, books, "2026-09-30")
	if q.Status != masterbook.StatusFiled || q.Result == nil || q.Result.Status != masterchangeapi.StatusNotComparable {
		t.Errorf("after the gap = %+v result %+v, want not_comparable", q, q.Result)
	}
}

// covers: A4
func TestMasterBookNoticeOnly(t *testing.T) {
	t.Parallel()
	const name = "AKRE CAPITAL MANAGEMENT LLC"
	notice := func(accession, form string, period contracts.Day) masterbook.Filing {
		f := filing("1112520", accession, period, name)
		f.Form = form
		return f
	}
	books := build(t, only(t, "akre"), "2026-12-25",
		notice("nt", "13F-NT", "2026-06-30"),
		notice("nta", "13F-NT/A", "2026-03-31"),
		notice("nt-q3", "13F-NT", "2026-09-30"),
		filing("1112520", "hr-q3", "2026-09-30", name, sh("037833100", 10, 100)))
	for period, accession := range map[contracts.Day]string{"2026-03-31": "nta", "2026-06-30": "nt"} {
		q := quarter(t, books, period)
		if q.Status != masterbook.StatusNoticeOnly || q.Result != nil || !slices.Equal(q.Accessions, []string{accession}) {
			t.Errorf("%s = %+v, want notice only", period, q)
		}
	}
	if q := quarter(t, books, "2026-09-30"); q.Status != masterbook.StatusFiled {
		t.Errorf("a quarter with holdings beside the notice = %+v, want filed", q)
	}
}

// covers: A2
func TestMasterBookSplitsByManagerName(t *testing.T) {
	t.Parallel()
	combined := filing("1001085", "bn", "2026-09-30", "BROOKFIELD Corp /ON/",
		sh("000000001", 1, 10, 2),    // another included manager
		sh("000000002", 2, 20, 1),    // Oaktree, under seq 1
		sh("000000003", 3, 30, 2, 1), // shared by both
		sh("000000004", 4, 40),       // the filer's own
		sh("67401P405", 5, 50, 1))    // Oaktree's, excluded by the list
	combined.Managers = []masterbook.IncludedManager{{Seq: 1, Name: "OAKTREE CAPITAL MANAGEMENT LP"},
		{Seq: 2, Name: "Brookfield Public Securities Group LLC"}}
	books := build(t, only(t, "oaktree"), "2026-12-25", combined)
	q := quarter(t, books, "2026-09-30")
	if q.Status != masterbook.StatusFiled || q.Result == nil {
		t.Fatalf("2026Q3 = %+v", q)
	}
	var got []string
	for _, h := range q.Result.Holdings {
		got = append(got, h.CUSIP)
	}
	if want := []string{"000000002", "000000003"}; !slices.Equal(got, want) || q.Result.V != 50 {
		t.Errorf("holdings = %v V=%d, want %v V=50", got, q.Result.V, want)
	}
}

// covers: A3
// A filing of another filer name, or a combined filing with no row under the manager's name, is a name mismatch and
// not an empty portfolio.
func TestMasterBookNameMismatch(t *testing.T) {
	t.Parallel()
	combined := filing("1001085", "bn", "2026-09-30", "BROOKFIELD Corp /ON/", sh("000000001", 1, 10, 2))
	combined.Managers = []masterbook.IncludedManager{{Seq: 2, Name: "Brookfield Public Securities Group LLC"}}
	wrong := filing("949509", "other", "2026-06-30", "SOMEONE ELSE LP", sh("000000001", 1, 10))
	books := build(t, only(t, "oaktree"), "2026-12-25", combined, wrong)
	for _, period := range []contracts.Day{"2026-06-30", "2026-09-30"} {
		q := quarter(t, books, period)
		if q.Status != masterbook.StatusNameMismatch || q.Result != nil || len(q.Accessions) != 1 {
			t.Errorf("%s = %+v result %+v, want name mismatch", period, q, q.Result)
		}
	}
}

// covers: A3
// A quarter whose filing window is open is listed, and a manager who has not filed is not yet, not missing. The
// deadline is 45 days after the quarter, moved past a weekend and past the February holiday.
func TestMasterBookFilingWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		today, last contracts.Day
		status      masterbook.Status
	}{
		{"2026-10-01", "2026-09-30", masterbook.StatusNotYet},
		{"2026-11-16", "2026-09-30", masterbook.StatusNotYet}, // 11-14 is a Saturday
		{"2026-11-17", "2026-09-30", masterbook.StatusMissing},
		{"2026-02-17", "2025-12-31", masterbook.StatusNotYet}, // 02-14 Saturday, 02-16 a holiday
		{"2026-02-18", "2025-12-31", masterbook.StatusMissing},
		{"2026-09-30", "2026-06-30", masterbook.StatusMissing}, // the quarter has not ended
	} {
		books := build(t, only(t, "akre"), tc.today)
		q := books[0].Quarters[len(books[0].Quarters)-1]
		if q.Period != tc.last || q.Status != tc.status {
			t.Errorf("on %s the last quarter is %s %s, want %s %s", tc.today, q.Period, q.Status, tc.last, tc.status)
		}
	}
}
