package pgtest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	dropAttempts = 10
	dropWait     = 500 * time.Millisecond
)

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// DropDatabase drops the throwaway database name with admin. A background worker (timescaledb) can reconnect between
// the termination of the sessions by WITH (FORCE) and the drop, which fails with SQLSTATE 55006; the drop is retried.
func DropDatabase(ctx context.Context, t testing.TB, admin *pgx.Conn, name string) {
	t.Helper()
	if err := dropDatabase(ctx, admin, name, func(d time.Duration) { <-time.After(d) }); err != nil {
		t.Errorf("drop database %s: %v", name, err)
	}
}

func dropDatabase(ctx context.Context, x execer, name string, wait func(time.Duration)) error {
	var err error
	for i := range dropAttempts {
		if i > 0 {
			wait(dropWait)
		}
		_, err = x.Exec(ctx, `DROP DATABASE IF EXISTS "`+name+`" WITH (FORCE)`)
		var pe *pgconn.PgError
		if err == nil || !errors.As(err, &pe) || pe.Code != "55006" {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("drop: %w", err)
	}
	return nil
}
