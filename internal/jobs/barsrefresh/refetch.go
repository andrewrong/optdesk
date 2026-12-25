package barsrefresh

import (
	"context"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// refetchKey carries the func of OnRefetch.
type refetchKey struct{}

// OnRefetch returns a context under which Run calls report when it pulls the whole history of a key again, with the
// day of what made it: the day of a dividend or split, or the run day when a stored close was restated.
func OnRefetch(ctx context.Context, report func(event contracts.Day)) context.Context {
	return context.WithValue(ctx, refetchKey{}, report)
}

func reportRefetch(ctx context.Context, event contracts.Day) {
	if report, ok := ctx.Value(refetchKey{}).(func(contracts.Day)); ok {
		report(event)
	}
}
