package statementcapture

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// heldDays answers positions for the (alias, day) pairs it holds.
type heldDays map[string]bool

func (h heldDays) Positions(_ context.Context, alias, day string) ([]store.Position, error) {
	if h[alias+"|"+day] {
		return []store.Position{{}}, nil
	}
	return nil, nil
}

func (h heldDays) Values(context.Context, string, string) ([]store.AccountValue, error) {
	return nil, nil
}

func TestGatewayAliasFilledOnlyOnDayWithoutCapture(t *testing.T) {
	t.Parallel()
	r := newRig()
	r.seed("gw", "20261105")
	r.seed("gw", "20261104")
	j, err := newJob(Config{Aliases: []string{"gw"}, Gateway: []string{"gw"}, Existing: heldDays{"gw|2026-11-05": true},
		Sections: r.sec, Account: r.acc, Marks: r.mk, Calendar: r.cal,
		Clock: clockwork.NewFakeClockAt(time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC))}, slog.New(slog.NewTextHandler(r.log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(context.Background(), "2026-11-06", nil)
	if res.Err != nil || res.Usable != 1 {
		t.Fatalf("result %+v", res)
	}
	if len(r.acc.order) != 1 || r.acc.order[0] != "gw:2026-11-04:flex" {
		t.Fatalf("written %v, want only the day without capture", r.acc.order)
	}
}

func TestGatewayAliasNeedsExistingReader(t *testing.T) {
	t.Parallel()
	r := newRig()
	_, err := newJob(Config{Aliases: []string{"gw"}, Gateway: []string{"gw"}, Sections: r.sec, Account: r.acc, Marks: r.mk,
		Calendar: r.cal, Clock: clockwork.NewFakeClock()}, slog.Default())
	if err == nil {
		t.Fatal("job built without a reader of existing captures")
	}
}

var _ contracts.Job = (*job)(nil)
