//go:build pg

package thirteenfpg

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

func viewsDatabase(t *testing.T) string {
	t.Helper()
	return pgtest.NewDatabase(t, []string{"ot_w_fundamental", "ot_ro_pages"}, "0113_thirteenf.sql",
		"0116_thirteenf_views.sql")
}

// covers: A6
func TestPageRoleReadsManyFilingsThroughViewsPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := viewsDatabase(t)
	w, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_fundamental"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	doc := func(cik, accession, period string) thirteenf.Document {
		d := sample()
		d.Filing.CIK, d.Filing.Accession, d.Filing.Period = cik, accession, contracts.Day(period)
		return d
	}
	first := doc("42", "a", "2026-06-30")
	second := doc("42", "b", "2026-09-30")
	other := doc("1067983", "c", "2026-09-30")
	other.Managers = nil
	notice := doc("1067983", "d", "2026-09-30")
	notice.Filing.Form, notice.Holdings = "13F-NT", nil
	notice.Filing.AcceptedAt = notice.Filing.AcceptedAt.AddDate(0, 0, 1)
	for _, d := range []thirteenf.Document{second, notice, first, other,
		doc("42", "too-old", "2026-03-31"), doc("7", "not-asked", "2026-09-30")} {
		save(t, w, d, true)
	}
	r, err := OpenViews(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	// A CIK is asked with or without its leading zeros.
	got, err := r.FilingsOf(ctx, []string{"0000000042", "1067983"}, "2026-06-30")
	if err != nil {
		t.Fatal(err)
	}
	if want := []thirteenf.Document{other, notice, first, second}; !reflect.DeepEqual(got, want) {
		var ids []string
		for _, d := range got {
			ids = append(ids, d.Filing.Accession)
		}
		if !slices.Equal(ids, []string{"c", "d", "a", "b"}) {
			t.Fatalf("filings = %v, want [c d a b]", ids)
		}
		t.Errorf("documents = %+v, want %+v", got, want)
	}
	if none, err := r.FilingsOf(ctx, nil, "2026-06-30"); err != nil || none == nil || len(none) != 0 {
		t.Errorf("no CIK = %#v, %v", none, err)
	}
}

// covers: A6
func TestPageRoleCannotWriteMastersPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, viewsDatabase(t), "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	for _, q := range []string{`SELECT * FROM rd.master_filing_r1`, `SELECT * FROM rd.master_holding_r1`} {
		if _, err := c.Exec(ctx, q); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
	for _, q := range []string{
		`DELETE FROM rd.master_filing_r1`, `UPDATE rd.master_holding_r1 SET amount = 1`,
		`DELETE FROM masters.holding`, `UPDATE masters.filing SET form = 'x'`, `SELECT * FROM masters.filing`,
		`INSERT INTO masters.filing_manager VALUES ('1', 'a', 1, '', '', '')`,
	} {
		if _, err := c.Exec(ctx, q); err == nil {
			t.Errorf("%s succeeded as ot_ro_pages", q)
		}
	}
}
