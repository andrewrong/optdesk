package workitempg

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

const givenUpSQL = selectSQL + ` WHERE state = 'given_up' ORDER BY day, dataset_id, subject_key`

// GivenUpReader reads the items given up, for the notice of them.
type GivenUpReader struct{ store }

// OpenGivenUp is Open for the notice; the role ot_runner reads the view.
func OpenGivenUp(ctx context.Context, dsn string) (*GivenUpReader, error) {
	s, err := connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &GivenUpReader{store: *s}, nil
}

// GivenUp returns every item in the state given_up, the earliest day first.
func (r *GivenUpReader) GivenUp(ctx context.Context) ([]workitemapi.Item, error) {
	items, err := r.query(ctx, givenUpSQL)
	if err != nil {
		return nil, fmt.Errorf("workitempg: given up: %w", err)
	}
	return items, nil
}
