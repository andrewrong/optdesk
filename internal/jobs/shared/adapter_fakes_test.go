package shared

import (
	"context"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

type fakeAdapter struct {
	name string
	rows []sources.Row
	err  error

	mu    sync.Mutex
	calls []sources.SeriesRequest
}

func (f *fakeAdapter) Name() string { return f.name }

func (f *fakeAdapter) Fetch(_ context.Context, req sources.SeriesRequest) ([]sources.Row, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	return f.rows, f.err
}

type kindErr struct{ kind contracts.ErrorKind }

func (e *kindErr) Error() string             { return "gateway timeout" }
func (e *kindErr) Kind() contracts.ErrorKind { return e.kind }
