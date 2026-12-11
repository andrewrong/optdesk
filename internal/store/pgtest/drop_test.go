package pgtest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

type fakeExec struct {
	errs  []error
	calls int
}

func (f *fakeExec) Exec(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
	i := f.calls
	f.calls++
	if i < len(f.errs) {
		return pgconn.CommandTag{}, f.errs[i]
	}
	return pgconn.CommandTag{}, nil
}

var errInUse = &pgconn.PgError{Code: "55006", Message: "database is being accessed by other users"}

// covers: A1
func TestDropRetriesWhileDatabaseInUse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		errs      []error
		wantErr   bool
		wantCalls int
	}{
		{"in use twice then dropped", []error{errInUse, errInUse}, false, 3},
		{"other error is not retried", []error{errors.New("boom")}, true, 1},
		{"always in use gives up", slices.Repeat([]error{errInUse}, 12), true, 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := &fakeExec{errs: tt.errs}
			err := dropDatabase(context.Background(), f, "x", func(time.Duration) {})
			if (err != nil) != tt.wantErr || f.calls != tt.wantCalls {
				t.Fatalf("err %v calls %d, want err %v calls %d", err, f.calls, tt.wantErr, tt.wantCalls)
			}
		})
	}
}
