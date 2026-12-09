package optionopen

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Recapturer is the manual re-capture of a pull job (docs/design/job-console.md): it asks the broker again for the
// planned contracts of the day, through the same core as the scheduled pull, and writes the rows under the same keys.
// An empty symbol is the whole market; a symbol is one underlying and nothing else is asked. fresh names the symbols
// that came back with at least one usable (ok) row; a symbol that returned nothing usable is not in it.
type Recapturer interface {
	Recapture(ctx context.Context, day contracts.Day, symbol string) (res contracts.JobResult, fresh []string)
}

var (
	_ Recapturer = (*pull)(nil)
	_ Recapturer = (*jpPull)(nil)
)

// Recapture asks the planned contracts of the day again (see Recapturer).
func (p *pull) Recapture(ctx context.Context, day contracts.Day, symbol string) (contracts.JobResult, []string) {
	return p.recapture(ctx, day, symbol, func(c context.Context, b batch) ([]contracts.OptionOpen, contracts.TypedError) {
		rows, _, _, _, terr := p.runKeyOsi(c, b)
		return rows, terr
	})
}

// Recapture is the re-capture of the JP pull: the same steps over its own key run.
func (p *jpPull) Recapture(ctx context.Context, day contracts.Day, symbol string) (contracts.JobResult, []string) {
	return p.recapture(ctx, day, symbol, func(c context.Context, b batch) ([]contracts.OptionOpen, contracts.TypedError) {
		rows, _, terr := p.runKey(c, b)
		return rows, terr
	})
}

// recapture reads the plan of day, keeps the items of symbol (all without one) and runs each batch with every item
// asked. It refuses a day other than the date of the clock and a symbol the plan lacks, before any broker call.
func (p *pull) recapture(ctx context.Context, day contracts.Day, symbol string,
	runKey func(context.Context, batch) ([]contracts.OptionOpen, contracts.TypedError)) (contracts.JobResult, []string) {
	if today := contracts.Day(p.d.Clock.Now().In(p.loc).Format(time.DateOnly)); today != day {
		return contracts.JobResult{Err: newErr(contracts.Permanent, "re-capture of %s refused: the date of the clock is %s", day, today)}, nil
	}
	items, err := p.d.Plans.Plan(ctx, day, p.m.Slot)
	if err != nil {
		return contracts.JobResult{Err: newErr(contracts.Retryable, "plan: %v", err)}, nil
	}
	names, err := p.underlyingNames(ctx, items)
	if err != nil {
		return contracts.JobResult{Err: asTyped(err, contracts.Retryable)}, nil
	}
	if symbol != "" {
		items = slices.DeleteFunc(slices.Clone(items), func(it contracts.OptionOpenItem) bool {
			return !strings.EqualFold(names[int64(it.UnderlyingID)], symbol)
		})
	}
	if len(items) == 0 {
		return contracts.JobResult{Err: newErr(contracts.Permanent, "the plan of %s has no contract for %q", day, symbol)}, nil
	}
	var res contracts.JobResult
	usable := map[int]bool{}
	for _, b := range p.cutBatches(items) {
		b.fresh = true
		rows, terr := runKey(ctx, b)
		res.Returned += len(rows)
		for _, r := range rows {
			if r.Status == stOK {
				res.Usable++
				usable[r.UnderlyingID] = true
			}
		}
		if terr != nil {
			res.Err = terr
			break
		}
	}
	var fresh []string
	for id := range usable {
		fresh = append(fresh, names[int64(id)])
	}
	slices.Sort(fresh)
	return res, fresh
}

// underlyingNames maps the underlying ids of the items to their symbols.
func (p *pull) underlyingNames(ctx context.Context, items []contracts.OptionOpenItem) (map[int64]string, error) {
	var ids []int64
	for _, it := range items {
		if id := int64(it.UnderlyingID); !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	insts, err := p.d.Instruments.Instruments(ctx, ids)
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(insts))
	for _, in := range insts {
		names[in.ID] = in.Spec.Name
	}
	return names, nil
}
