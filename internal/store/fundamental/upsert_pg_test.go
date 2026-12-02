//go:build pg

package fundamental

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/pgtest"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/fundkey"
)

func openUpserter(t *testing.T, name string) (fundkey.FactUpserter, interface {
	FactsFiledBy(context.Context, string, string, contracts.Day) ([]contracts.FundamentalFact, error)
}) {
	t.Helper()
	s, err := Open(context.Background(), pgtest.ConnURL(t, name, "ot_w_fundamental"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s.(fundkey.FactUpserter), s
}

func retrievedOf(t *testing.T, name, doc string) time.Time {
	t.Helper()
	var at time.Time
	if err := pgtest.ConnAs(t, name).QueryRow(context.Background(),
		`SELECT retrieved_at FROM obs.fundamental_fact WHERE doc_id = $1`, doc).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestFactUpsertReplacesDifferingValue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	u, r := openUpserter(t, name)
	first := fact("a1", "Assets", "", "2024-12-31", "2025-02-01")
	if got, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{first}, "w1"); err != nil || got.Written != 1 {
		t.Fatalf("first = %+v, %v", got, err)
	}
	second := first
	second.Value = "13.5"
	second.RetrievedAt = first.RetrievedAt.Add(time.Hour)
	got, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{second}, "w2")
	if err != nil || got.Written != 1 || got.Unchanged != 0 {
		t.Fatalf("second = %+v, %v; want 1 written", got, err)
	}
	if !retrievedOf(t, name, "a1").Equal(second.RetrievedAt) {
		t.Error("retrieved_at did not move")
	}
	rows, err := r.FactsFiledBy(ctx, "sec", "cik:0000320193", "2025-06-30")
	if err != nil || len(rows) != 1 || rows[0].Value != "13.5" {
		t.Errorf("rows = %+v, %v; want the one replaced row", rows, err)
	}
}

func TestFactUpsertEqualKeepsRetrievedAt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	u, _ := openUpserter(t, name)
	first := fact("a1", "Assets", "", "2024-12-31", "2025-02-01")
	if _, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{first}, "w1"); err != nil {
		t.Fatal(err)
	}
	again := first
	again.RetrievedAt = first.RetrievedAt.Add(time.Hour)
	got, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{again}, "w2")
	if err != nil || got.Written != 0 || got.Unchanged != 1 {
		t.Fatalf("got %+v, %v; want 1 unchanged", got, err)
	}
	if !retrievedOf(t, name, "a1").Equal(first.RetrievedAt) {
		t.Error("retrieved_at moved for an equal fact")
	}
}

func TestRestatingFilingIsSecondRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	u, r := openUpserter(t, name)
	orig := fact("a1", "NetIncomeLoss", "2024-01-01", "2024-12-31", "2025-02-01")
	restated := fact("a2", "NetIncomeLoss", "2024-01-01", "2024-12-31", "2026-02-01")
	restated.Value = "99"
	if got, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{orig, restated}, "w"); err != nil || got.Written != 2 {
		t.Fatalf("got %+v, %v; want 2 written", got, err)
	}
	if n := count(t, name); n != 2 {
		t.Errorf("%d rows, want 2", n)
	}
	early, err := r.FactsFiledBy(ctx, "sec", "cik:0000320193", "2025-06-30")
	if err != nil || len(early) != 1 || early[0].DocID != "a1" {
		t.Errorf("early = %+v, %v; want only the first filing", early, err)
	}
}

func TestFactValueCheckRefusesNonDecimal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	u, _ := openUpserter(t, name)
	bad := fact("a1", "Assets", "", "2024-12-31", "2025-02-01")
	bad.Value = "twelve"
	_, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{bad}, "w")
	var te contracts.TypedError
	if err == nil || !asTyped(err, &te) || te.Kind() != contracts.Permanent {
		t.Errorf("err = %v, want Permanent", err)
	}
	if n := count(t, name); n != 0 {
		t.Errorf("%d rows, want 0", n)
	}
}

func TestFactsRoleCannotDelete(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	u, _ := openUpserter(t, name)
	if _, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{fact("a1", "Assets", "", "2024-12-31", "2025-02-01")}, "w"); err != nil {
		t.Fatal(err)
	}
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, "ot_w_fundamental"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	if _, err := c.Exec(ctx, `DELETE FROM obs.fundamental_fact`); err == nil {
		t.Error("the writer deleted a fact")
	}
	if n := count(t, name); n != 1 {
		t.Errorf("%d rows, want 1", n)
	}
}

func asTyped(err error, te *contracts.TypedError) bool { return errors.As(err, te) }

// periodReaderPG is the method of companydataapi.PeriodFactReader.
type periodReaderPG interface {
	FactsWithPeriodFiledBy(context.Context, string, string, contracts.Day) ([]contracts.FundamentalFact, error)
}

func periodFactPG(fy *int, fp string) contracts.FundamentalFact {
	f := fact("a1", "NetIncomeLoss", "2025-04-01", "2025-06-30", "2025-08-01")
	f.Fy, f.Fp, f.Frame = fy, fp, "CY2025Q2"
	return f
}

func TestUpsertFillsPeriodFieldsOfStoredRowPG(t *testing.T) { // new
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	u, r := openUpserter(t, name)
	if got, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{periodFactPG(nil, "")}, "w1"); err != nil || got.Written != 1 {
		t.Fatalf("first = %+v, %v", got, err)
	}
	fy := 2025
	got, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{periodFactPG(&fy, "Q2")}, "w2")
	if err != nil || got.Written != 1 || got.Unchanged != 0 {
		t.Fatalf("second = %+v, %v; want 1 written", got, err)
	}
	rows, err := r.(periodReaderPG).FactsWithPeriodFiledBy(ctx, "sec", "cik:0000320193", "2025-12-31")
	if err != nil || len(rows) != 1 || rows[0].Fy == nil || *rows[0].Fy != 2025 || rows[0].Fp != "Q2" || rows[0].Frame != "CY2025Q2" {
		t.Errorf("rows = %+v, %v; want the filled row", rows, err)
	}
}

func TestUpsertSamePeriodFieldsUnchangedPG(t *testing.T) { // new
	t.Parallel()
	ctx := context.Background()
	u, _ := openUpserter(t, newDatabase(t))
	fy := 2025
	if _, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{periodFactPG(&fy, "Q2")}, "w1"); err != nil {
		t.Fatal(err)
	}
	got, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{periodFactPG(&fy, "Q2")}, "w2")
	if err != nil || got.Written != 0 || got.Unchanged != 1 {
		t.Errorf("second = %+v, %v; want 1 unchanged", got, err)
	}
}

func TestFactsWithPeriodFiledByReturnsPeriodFieldsPG(t *testing.T) { // new
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	u, r := openUpserter(t, name)
	fy := 2025
	rows := []contracts.FundamentalFact{
		periodFactPG(&fy, "Q2"),
		fact("a1", "Assets", "", "2025-06-30", "2025-08-01"),
	}
	if err := r.(store.FactStore).InsertFacts(ctx, rows); err != nil {
		t.Fatal(err)
	}
	_ = u
	got, err := r.(periodReaderPG).FactsWithPeriodFiledBy(ctx, "sec", "cik:0000320193", "2025-12-31")
	if err != nil || len(got) != 2 {
		t.Fatalf("rows = %+v, %v; want 2", got, err)
	}
	for _, g := range got {
		switch g.Concept {
		case "NetIncomeLoss":
			if g.Fy == nil || *g.Fy != 2025 || g.Fp != "Q2" || g.Frame != "CY2025Q2" {
				t.Errorf("duration fact = %+v", g)
			}
		case "Assets":
			if g.Fy != nil || g.Fp != "" || g.Frame != "" {
				t.Errorf("fact with no period = %+v, want fy nil, fp and frame empty", g)
			}
		}
	}
}

func TestUpsertAsFundamentalRoleCanReadNewColumns(t *testing.T) { // new
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	u, _ := openUpserter(t, name) // connects as ot_w_fundamental, not the owner
	fy := 2025
	if _, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{periodFactPG(&fy, "Q2")}, "w1"); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	got, err := u.UpsertFacts(ctx, []contracts.FundamentalFact{periodFactPG(&fy, "FY")}, "w2")
	if err != nil {
		if strings.Contains(err.Error(), "permission denied for column") {
			t.Fatalf("the role lacks a grant on the new columns: %v", err)
		}
		t.Fatalf("second upsert: %v", err)
	}
	if got.Written != 1 {
		t.Errorf("count = %+v, want the changed fp written", got)
	}
}

func TestRolesCanSelectFactViewR2(t *testing.T) { // new
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	for _, role := range []string{"ot_ro_pages", "ot_w_fundamental"} {
		c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, role))
		if err != nil {
			t.Fatalf("%s: connect: %v", role, err)
		}
		_, err = c.Exec(ctx, `SELECT fy, fp, frame FROM rd.fundamental_fact_r2`)
		_ = c.Close(ctx)
		if err != nil {
			t.Errorf("%s: %v", role, err)
		}
	}
}
