//go:build pg

package pgtest

import (
	"context"
	"testing"
)

// TestEmbeddedPgStartsAndServesQueries starts the embedded server whatever PGHOST says (cache dir, template copy and
// short socket dir), runs a query, creates and drops a database, and stops the server.
func TestEmbeddedPgStartsAndServesQueries(t *testing.T) {
	t.Setenv("PGHOST", "")
	ctx := context.Background()
	if err := StartEmbedded(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() {
		if err := StopEmbedded(); err != nil {
			t.Errorf("stop: %v", err)
		}
	})
	c := ConnAs(t, "postgres")
	var one int
	if err := c.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil || one != 1 {
		t.Fatalf("select 1 = %d, %v", one, err)
	}
	if _, err := c.Exec(ctx, `CREATE DATABASE embedded_probe`); err != nil {
		t.Fatalf("create database: %v", err)
	}
	if _, err := c.Exec(ctx, `DROP DATABASE embedded_probe`); err != nil {
		t.Fatalf("drop database: %v", err)
	}
}
