//go:build pg

package strategyresultpg

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// TestMain starts the embedded Postgres before any test reads the libpq environment (PGHOST unset); with PGHOST set
// the external server is used as it is.
func TestMain(m *testing.M) {
	if pgtest.SelectConfig(os.Getenv).Embedded {
		if err := pgtest.StartEmbedded(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, "start embedded postgres:", err)
			os.Exit(1)
		}
	}
	pgtest.Main(m)
}
