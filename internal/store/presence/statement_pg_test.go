//go:build pg

package presence_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

var accountRoles = []string{"ot_owner", "ot_runner", "ot_w_series_fred", "ot_ro_pages", "ot_w_account"}

// statementDatabase makes a database with the account tables and returns a presence reader over it that knows the
// statement aliases wife and daughter, and the administrator connection to seed rows.
func statementDatabase(t *testing.T) (*presence.Reader, *pgx.Conn) {
	t.Helper()
	name := pgtest.NewDatabase(t, accountRoles, "0002_series.sql", "0019_account.sql")
	r, err := presence.Open(context.Background(), pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r.WithStatementAliases([]string{"wife", "daughter"}), pgtest.ConnAs(t, name)
}

func seedCapture(t *testing.T, c *pgx.Conn, alias, day, status string) {
	t.Helper()
	id := fmt.Sprintf("%s-%s-%s", alias, day, status)
	if _, err := c.Exec(context.Background(),
		`INSERT INTO account.capture (capture_id, alias, captured_at, session_day, status) VALUES ($1, $2, now(), $3::date, $4)`,
		id, alias, day, status); err != nil {
		t.Fatal(err)
	}
}

func TestStatementKeyPresentWhenEveryAliasHasRows(t *testing.T) {
	t.Parallel()
	// covers: A1
	r, c := statementDatabase(t)
	seedCapture(t, c, "wife", "2026-12-02", "ok")
	seedCapture(t, c, "daughter", "2026-12-02", "ok")
	got, err := r.Lookup(context.Background(), "account.capture", "flex", "2026-12-02")
	if err != nil || !got.Present {
		t.Fatalf("got %+v, %v; want present", got, err)
	}
}

func TestStatementKeyMissingWhenAnyAliasLacksRows(t *testing.T) {
	t.Parallel()
	// covers: A2
	r, c := statementDatabase(t)
	seedCapture(t, c, "wife", "2026-12-02", "ok")
	seedCapture(t, c, "daughter", "2026-12-02", "failed") // not usable
	seedCapture(t, c, "wife", "2026-12-03", "ok")         // daughter has no row at all
	for _, day := range []string{"2026-12-02", "2026-12-03"} {
		got, err := r.Lookup(context.Background(), "account.capture", "flex", presenceDay(day))
		if err != nil || got.Present {
			t.Fatalf("%s: got %+v, %v; want missing", day, got, err)
		}
	}
}

func presenceDay(day string) completeness.ObservationDay { return completeness.ObservationDay(day) }
