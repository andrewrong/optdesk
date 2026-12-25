package optionopen

import (
	"context"
	"errors"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// fenceLost is the cause of ctx when it was cancelled because the instance fence was lost, otherwise nil. The writes
// that outlive a cut ask it first: without the fence nothing is written. The cause says so itself, because the error
// is declared by the runner in a package the jobs do not import.
func fenceLost(ctx context.Context) error {
	cause := context.Cause(ctx)
	var lost interface{ FenceLost() bool }
	if errors.As(cause, &lost) && lost.FenceLost() {
		return cause
	}
	return nil
}

// fenceLostErr is fenceLost as the error that ends a list run.
func fenceLostErr(ctx context.Context) contracts.TypedError {
	if err := fenceLost(ctx); err != nil {
		return asTyped(err, contracts.Retryable)
	}
	return nil
}

// putList stores the row of a group, also after a cut, but not after a lost fence.
func (r *listRun) putList(ctx context.Context, rec openquote.ListRecord) contracts.TypedError {
	if terr := fenceLostErr(ctx); terr != nil {
		return terr
	}
	if err := r.j.d.ListStore.PutLists(context.WithoutCancel(ctx), []openquote.ListRecord{rec}); err != nil {
		return asTyped(err, contracts.Retryable)
	}
	return nil
}
