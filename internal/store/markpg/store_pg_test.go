//go:build pg

package markpg

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/pgtest"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/mark"
)

// newDatabase makes a throwaway database with the roles, the schemas account and rd and migration 0026.
func newDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	name := pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_runner", "ot_w_posmark"})
	raw, err := os.ReadFile("../../../migrations/0026_position_mark.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	c := pgtest.ConnAs(t, name)
	if _, err := c.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS rd; CREATE SCHEMA IF NOT EXISTS account`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
		t.Fatalf("apply 0026: %v", err)
	}
	// Earlier migrations (0006, 0007) grant USAGE on rd to ot_ro_pages; this database holds only 0026.
	if _, err := c.Exec(ctx, `GRANT USAGE ON SCHEMA rd TO ot_ro_pages`); err != nil {
		t.Fatal(err)
	}
	return name
}

func mk(capture string, con int64, attempt int, basis, price string, at time.Time) mark.PositionMark {
	return mark.PositionMark{CaptureID: capture, Alias: "main", MarkedAt: at, SessionDay: "2026-11-09", ConID: con,
		Attempt: attempt, Currency: "USD", Basis: basis, Price: price, Status: "ok"}
}

func TestStoreWriteAndReadBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_posmark"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	t0 := time.Date(2026, 11, 9, 15, 0, 0, 0, time.UTC)

	if got, err := st.Marks(ctx, "main", "2026-11-09"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty: %#v %v", got, err)
	}
	if err := st.WriteMarks(ctx, []mark.PositionMark{mk("old", 5, 1, mark.BasisMid, "9", t0.Add(-time.Hour)),
		mk("c1", 20, 1, mark.BasisNone, "", t0), mk("c1", 10, 1, mark.BasisMid, "1.25", t0)}); err != nil {
		t.Fatal(err)
	}
	if err := st.WriteMarks(ctx, []mark.PositionMark{mk("c1", 10, 1, mark.BasisLast, "9", t0),
		mk("c1", 20, 2, mark.BasisClose, "3.5", t0.Add(time.Minute))}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Marks(ctx, "main", "2026-11-09")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ConID != 10 || got[1].ConID != 20 || got[0].CaptureID != "c1" {
		t.Fatalf("want c1 rows 10, 20: %#v", got)
	}
	if got[0].Basis != mark.BasisMid || got[0].Price != "1.25" {
		t.Fatalf("existing key must stay: %#v", got[0])
	}
	if got[1].Attempt != 2 || got[1].Basis != mark.BasisClose || got[1].Price != "3.5" {
		t.Fatalf("highest attempt must win: %#v", got[1])
	}
	if got[0].Bid != "" || !got[0].MarkedAt.Equal(t0) || got[0].SessionDay != "2026-11-09" {
		t.Fatalf("mapping: %#v", got[0])
	}
	if other, _ := st.Marks(ctx, "spouse", "2026-11-09"); len(other) != 0 {
		t.Fatalf("accounts are never pooled: %#v", other)
	}
}

func TestRolesCannotUpdateAndPagesReadTheViewOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_posmark"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if err := st.WriteMarks(ctx, []mark.PositionMark{mk("c1", 1, 1, mark.BasisMid, "1", time.Now().UTC())}); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"ot_w_posmark", "ot_ro_pages", "ot_runner"} {
		c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, user))
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{`UPDATE account.position_mark SET price = 2`, `DELETE FROM account.position_mark`,
			`TRUNCATE account.position_mark`} {
			if _, err := c.Exec(ctx, q); err == nil {
				t.Errorf("%s: %s succeeded", user, q)
			}
		}
		_, tableErr := c.Exec(ctx, `SELECT count(*) FROM account.position_mark`)
		_, viewErr := c.Exec(ctx, `SELECT count(*) FROM rd.account_position_mark_r1`)
		switch user {
		case "ot_w_posmark":
			if tableErr != nil || viewErr != nil {
				t.Errorf("writer: table %v view %v", tableErr, viewErr)
			}
		case "ot_ro_pages":
			if tableErr == nil || viewErr != nil {
				t.Errorf("pages: table %v view %v", tableErr, viewErr)
			}
		case "ot_runner":
			if tableErr == nil || viewErr == nil {
				t.Errorf("runner: table %v view %v", tableErr, viewErr)
			}
		}
		_ = c.Close(ctx)
	}
}
