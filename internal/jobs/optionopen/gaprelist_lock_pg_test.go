//go:build pg

package optionopen

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// covers: A1
func TestGapPGDatabaseHoldsSharedRoleLockPG(t *testing.T) {
	gapPGDatabase(t)
	ctx := context.Background()
	// Advisory locks are per database: the other pg packages take lock 54 in PGDATABASE before they create the
	// server-wide roles, so this package must hold it there for them to wait.
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, os.Getenv("PGDATABASE"), ""))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close(ctx) })
	var got bool
	require.NoError(t, c.QueryRow(ctx, `SELECT pg_try_advisory_lock(54)`).Scan(&got))
	require.False(t, got, "advisory lock 54 of PGDATABASE is free while the gap relist database is in use")
}
