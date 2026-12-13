package shared

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/andrewrong/optdesk/internal/sources"
)

// Router is a sources.Adapter that serves a request from the first adapter of its rank that answers.
// A source that does not serve the key is skipped silently; a source that fails is skipped with one INFO line.
type Router struct {
	log    *slog.Logger
	byName map[string]sources.Adapter
	rank   []string
	perKey map[string][]string
}

// NewRouter builds a Router. byName holds the adapters by name; rank is the default order of names and
// perKey overrides it for one series key. A name in a rank that has no adapter is an error.
func NewRouter(log *slog.Logger, byName map[string]sources.Adapter, rank []string, perKey map[string][]string) (*Router, error) {
	if log == nil {
		log = slog.Default()
	}
	check := func(names []string) error {
		for _, n := range names {
			if _, ok := byName[n]; !ok {
				return fmt.Errorf("shared: rank names %q, which has no adapter", n)
			}
		}
		return nil
	}
	if err := check(rank); err != nil {
		return nil, err
	}
	for key, names := range perKey {
		if err := check(names); err != nil {
			return nil, fmt.Errorf("rank of %s: %w", key, err)
		}
	}
	return &Router{log: log, byName: byName, rank: rank, perKey: perKey}, nil
}

// Name is "router".
func (*Router) Name() string { return "router" }

// Fetch asks the adapters of the rank of req.Key in order and returns the first answer. When every adapter
// fails it returns the last error; when none serves the key it returns sources.ErrNotServed.
func (r *Router) Fetch(ctx context.Context, req sources.SeriesRequest) ([]sources.Row, error) {
	names, ok := r.perKey[req.Key]
	if !ok {
		names = r.rank
	}
	var last, missing error
	for i, name := range names {
		rows, err := r.byName[name].Fetch(ctx, req)
		if err == nil {
			return rows, nil
		}
		if errors.Is(err, sources.ErrNotServed) {
			missing = err
			continue
		}
		last = err
		if ctx.Err() != nil {
			return nil, err
		}
		if i+1 < len(names) {
			next := names[i+1]
			r.log.Info("source fallback", "series", req.Key, "kind", string(req.Kind), "failed", name, "next", next, "error", err.Error())
		}
	}
	if last != nil {
		return nil, last
	}
	if missing != nil {
		r.log.Warn("source: key not fetched", "series", req.Key, "kind", string(req.Kind), "reason", missing.Error())
		return nil, missing
	}
	return nil, sources.ErrNotServed
}
