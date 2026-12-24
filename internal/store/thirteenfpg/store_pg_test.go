//go:build pg

package thirteenfpg

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

// openPG makes a throwaway database with the migration and opens the store as ot_w_fundamental.
func openPG(t *testing.T) (thirteenf.Store, *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	name := pgtest.NewDatabase(t, []string{"ot_w_fundamental"}, "0113_thirteenf.sql")
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_fundamental"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	admin, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	return st, admin
}

func rowCounts(t *testing.T, c *pgx.Conn) [3]int {
	t.Helper()
	var n [3]int
	err := c.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM masters.filing),
		(SELECT count(*) FROM masters.filing_manager), (SELECT count(*) FROM masters.holding)`).Scan(&n[0], &n[1], &n[2])
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func save(t *testing.T, st thirteenf.Store, doc thirteenf.Document, want bool) {
	t.Helper()
	saved, err := st.SaveFiling(context.Background(), doc)
	if err != nil || saved != want {
		t.Fatalf("SaveFiling(%s) = %v, %v, want %v, nil", doc.Filing.Accession, saved, err, want)
	}
}

// covers: A5
func TestSaveFilingTwiceKeepsOnePG(t *testing.T) {
	t.Parallel()
	st, admin := openPG(t)
	save(t, st, sample(), true)
	before := rowCounts(t, admin)
	changed := sample()
	changed.Filing.ManagerName = "Another Name"
	changed.Holdings = append(changed.Holdings, changed.Holdings[0])
	save(t, st, changed, false)
	if after := rowCounts(t, admin); after != before || after != [3]int{1, 2, 2} {
		t.Errorf("rows = %v after the second save, %v before, want [1 2 2]", after, before)
	}
}

// covers: A6
func TestFilingRoundTripPG(t *testing.T) {
	t.Parallel()
	st, _ := openPG(t)
	doc := sample()
	// The same CUSIP again without other managers, a call option, and no acceptance instant.
	doc.Holdings = append(doc.Holdings, thirteenf.Holding{Issuer: "ACME", Class: "COM", CUSIP: "000000001",
		ValueUSD: 1, Amount: 1, AmountType: "SH", PutCall: "Call", Discretion: "SOLE", VotingShared: 1})
	doc.Filing.AcceptedAt = time.Time{}
	save(t, st, doc, true)
	got, found, err := st.Filing(context.Background(), doc.Filing.CIK, doc.Filing.Accession)
	if err != nil || !found || !reflect.DeepEqual(got, doc) {
		t.Fatalf("Filing = %+v, %v, %v, want %+v", got, found, err, doc)
	}
	if _, found, err := st.Filing(context.Background(), doc.Filing.CIK, "none"); err != nil || found {
		t.Errorf("unknown filing: found=%v err=%v", found, err)
	}
}

// covers: A7
func TestFilingsByCIKFromPeriodPG(t *testing.T) {
	t.Parallel()
	st, _ := openPG(t)
	add := func(cik, accession, form, period string, accepted int) {
		doc := thirteenf.Document{Filing: sample().Filing}
		f := &doc.Filing
		f.CIK, f.Accession, f.Form = cik, accession, form
		f.Period = contracts.Day(period)
		f.AcceptedAt = time.Date(2026, 12, accepted, 0, 0, 0, 0, time.UTC)
		save(t, st, doc, true)
	}
	add("1067983", "amendment", "13F-HR/A", "2026-06-30", 3)
	add("1067983", "notice", "13F-NT", "2026-09-30", 1)
	add("1067983", "original", "13F-HR", "2026-06-30", 2)
	add("1067983", "too-old", "13F-HR", "2026-03-31", 1)
	add("42", "other-cik", "13F-HR", "2026-09-30", 1)
	list, err := st.Filings(context.Background(), "1067983", "2026-06-30")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range list {
		got = append(got, f.Accession)
	}
	if want := []string{"original", "amendment", "notice"}; !slices.Equal(got, want) {
		t.Errorf("filings = %v, want %v", got, want)
	}
}
