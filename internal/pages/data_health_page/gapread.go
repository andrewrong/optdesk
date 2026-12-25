// gapread.go reads the gaps of the datasets side by side, each under a time limit, so that one slow or hanging
// read costs its own dataset and not the page.
package data_health_page

import (
	"context"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/gapview"
)

const (
	gapReadTimeout = 2 * time.Second // one dataset
	gapReadBudget  = 4 * time.Second // all datasets, under the 5 seconds of the page
	gapReadWorkers = 8
)

// gapRead is the answer of GapView for one dataset.
type gapRead struct {
	res gapview.Result
	ok  bool
	err error
}

// readGaps reads the gaps of each dataset of from, over [from[dataset], in.Today], at most gapReadWorkers at once.
func readGaps(ctx context.Context, in Input, from map[string]contracts.Day) map[string]gapRead {
	out := make(map[string]gapRead, len(from))
	if in.Gaps == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, gapReadBudget)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, gapReadWorkers)
	for dataset, first := range from {
		wg.Go(func() {
			var r gapRead
			select {
			case slots <- struct{}{}:
				r = readGap(ctx, in, dataset, first)
				<-slots
			case <-ctx.Done():
				r.err = ctx.Err()
			}
			mu.Lock()
			defer mu.Unlock()
			out[dataset] = r
		})
	}
	wg.Wait()
	return out
}

// readGap stops waiting at the time limit, also for a reader that ignores its context; such a call ends on its own
// and its answer is dropped.
func readGap(ctx context.Context, in Input, dataset string, from contracts.Day) gapRead {
	ctx, cancel := context.WithTimeout(ctx, gapReadTimeout)
	defer cancel()
	done := make(chan gapRead, 1)
	go func() {
		res, ok, err := in.Gaps.Dataset(ctx, dataset, completeness.ObservationDay(from), completeness.ObservationDay(in.Today))
		done <- gapRead{res: res, ok: ok, err: err}
	}()
	select {
	case r := <-done:
		return r
	case <-ctx.Done():
		return gapRead{err: ctx.Err()}
	}
}
