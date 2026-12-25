package reconcile

import (
	"context"
	"maps"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

// planned is the answer of one Plan call.
type planned struct {
	keys []contracts.ExpectedKey
	hash string
	err  error
}

type jobDay struct {
	job string
	day contracts.Day
}

// planCache holds the Plan answers of one Reconcile, so that it asks each job once per day.
type planCache struct {
	mu sync.Mutex
	m  map[jobDay]planned
}

type planCacheKey struct{}

// withPlanCache is ctx under which planOf remembers its answers.
func withPlanCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, planCacheKey{}, &planCache{m: map[jobDay]planned{}})
}

// cacheOf is the plan cache of ctx, nil when it has none; the methods of a nil cache do nothing.
func cacheOf(ctx context.Context) *planCache {
	c, _ := ctx.Value(planCacheKey{}).(*planCache)
	return c
}

// planOf is job.Plan for day, asked once per cache.
func planOf(ctx context.Context, job contracts.Job, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	c := cacheOf(ctx)
	if c == nil {
		shared.WalkOf(ctx).Asked(day, job.ID())
		return job.Plan(ctx, day)
	}
	id := jobDay{job.ID(), day}
	c.mu.Lock()
	p, ok := c.m[id]
	c.mu.Unlock()
	if !ok {
		shared.WalkOf(ctx).Asked(day, job.ID())
		p.keys, p.hash, p.err = job.Plan(ctx, day)
		c.mu.Lock()
		c.m[id] = p
		c.mu.Unlock()
	}
	return p.keys, p.hash, p.err
}

// seed puts the answers of an earlier check for day in the cache, but those of the jobs of ask.
func (c *planCache) seed(day contracts.Day, before map[string]planned, ask map[string]bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for job, p := range before {
		if _, ok := c.m[jobDay{job, day}]; !ok && !ask[job] {
			c.m[jobDay{job, day}] = p
		}
	}
}

// answered is before with the answers the cache holds for day; a failed Plan is not kept.
func (c *planCache) answered(day contracts.Day, before map[string]planned) map[string]planned {
	out := maps.Clone(before)
	if out == nil {
		out = map[string]planned{}
	}
	if c == nil {
		return out
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, p := range c.m {
		switch {
		case id.day != day:
		case p.err != nil:
			delete(out, id.job)
		default:
			out[id.job] = p
		}
	}
	return out
}

func dependsOn(j contracts.Job, feeds map[string]map[string]bool, in map[string]bool) bool {
	for _, up := range runner.RulesOf(j).After {
		if in[up] {
			return true
		}
	}
	for from := range feeds[j.ID()] {
		if in[from] {
			return true
		}
	}
	return false
}

// andDependents are ids with the jobs that depend on them, by After or by an input, directly or not.
func (r *reconciler) andDependents(ids []string, feeds map[string]map[string]bool) map[string]bool {
	in := map[string]bool{}
	for _, id := range ids {
		in[id] = true
	}
	for n := -1; n != len(in); {
		n = len(in)
		for _, j := range r.jobs {
			if dependsOn(j, feeds, in) {
				in[j.ID()] = true
			}
		}
	}
	return in
}
