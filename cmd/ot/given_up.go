package main

import (
	"cmp"
	"context"
	_ "embed"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/workitem"
	"github.com/andrewrong/optdesk/internal/store/workitempg"
)

// The notice of the items the work ledger gave up (docs/contracts/store/workitem.md).

// extGivenUp is the key of the deps of the notice in extDeps.
const extGivenUp = "givenup"

var (
	//go:embed given_up_zh.tmpl
	givenUpSource string
	givenUpText   = template.Must(template.New("given_up").Parse(givenUpSource))
)

// reAccountID is the shape of an IBKR account id, which no notice holds.
var reAccountID = regexp.MustCompile(`\b[DU]{1,2}\d{6,}\b`)

// givenUpListed is the most items one message lists.
const givenUpListed = 5

// givenUpReader reads the items the ledger has given up.
type givenUpReader interface {
	GivenUp(ctx context.Context) ([]workitem.Item, error)
	Close() error
}

// givenUpDeps opens the reader of the notice with the runner line.
type givenUpDeps struct {
	open func(ctx context.Context, dsn string) (givenUpReader, error)
}

// givenUpEvery is how often the notice looks at the ledger: items given up in between are one message.
const givenUpEvery = 10 * time.Minute

// givenUpTimeout bounds one pass.
const givenUpTimeout = time.Minute

func init() {
	extDeps[extGivenUp] = func() any {
		return givenUpDeps{open: func(ctx context.Context, dsn string) (givenUpReader, error) {
			r, err := workitempg.OpenGivenUp(ctx, dsn)
			if err != nil {
				return nil, err
			}
			return r, nil
		}}
	}
}

// givenUpNotifier tells the owner of the items given up.
type givenUpNotifier struct {
	items  givenUpReader
	sent   store.SentStore
	sender notify.Sender
	// watch is the watch list, which gives a company its symbol.
	watch func() []jobs.WatchEntry
	log   *slog.Logger
}

// givenUpFacts are the facts of one message.
type givenUpFacts struct {
	Total, More int
	Items       []givenUpLine
}

// givenUpLine is one item of a message.
type givenUpLine struct {
	Dataset, Object string
	Day             contracts.Day
	Reason          string
}

// pass sends one message of the items given up. It never fails the caller: a problem is logged.
func (n *givenUpNotifier) pass(ctx context.Context) {
	items, err := n.items.GivenUp(ctx)
	if err != nil {
		n.warn("read the given up items failed", err)
		return
	}
	// What was recorded after the fact is no news.
	items = slices.DeleteFunc(items, recordedItem)
	items, err = n.unsaid(ctx, items)
	if err != nil {
		n.warn("read sent marks for the given up notice failed", err)
		return
	}
	if len(items) == 0 {
		return
	}
	// The newest day first.
	slices.SortFunc(items, func(a, b workitem.Item) int {
		return cmp.Or(cmp.Compare(b.Day, a.Day), cmp.Compare(a.DatasetID, b.DatasetID), cmp.Compare(a.SubjectKey, b.SubjectKey))
	})
	symbols := map[string]string{}
	for _, e := range n.watch() {
		symbols[barsrefresh.EntryKey(e)] = e.Contract.Symbol
	}
	listed := items[:min(len(items), givenUpListed)]
	facts := givenUpFacts{Total: len(items), More: len(items) - len(listed)}
	for _, it := range listed {
		facts.Items = append(facts.Items, givenUpLine{Dataset: it.DatasetID, Day: it.Day,
			Object: cmp.Or(symbols[it.SubjectKey], it.SubjectKey),
			Reason: reAccountID.ReplaceAllString(redactErrText(it.SourceReply), redactedText)})
	}
	var b strings.Builder
	if err := givenUpText.Execute(&b, facts); err != nil {
		n.warn("format the given up notice failed", err)
		return
	}
	if err := n.sender.Send(ctx, strings.TrimSpace(b.String())); err != nil {
		n.warn("send the given up notice failed", err)
		return
	}
	// Only after the send, so that a failed one is tried again. The items only counted are said too.
	for _, it := range items {
		if err := n.sent.MarkSent(ctx, givenUpRule(it), it.Day); err != nil {
			n.warn("mark the given up notice sent failed", err)
		}
	}
}

// givenUpRule is the rule id of the mark of one giving up of an item; its day is the day of the item. The time of the
// last try tells a second giving up, after the item was asked again by hand, from the first.
func givenUpRule(it workitem.Item) string {
	return "given_up:" + it.DatasetID + ":" + it.SubjectKey + ":" + it.LastTryAt.UTC().Format(time.RFC3339)
}

// unsaid are the items without a mark.
func (n *givenUpNotifier) unsaid(ctx context.Context, items []workitem.Item) ([]workitem.Item, error) {
	if len(items) == 0 {
		return nil, nil
	}
	first := slices.MinFunc(items, func(a, b workitem.Item) int { return cmp.Compare(a.Day, b.Day) }).Day
	marks, err := n.sent.SentSince(ctx, first)
	if err != nil {
		return nil, err
	}
	said := map[store.SentMark]bool{}
	for _, m := range marks {
		said[m] = true
	}
	return slices.DeleteFunc(items, func(it workitem.Item) bool {
		return said[store.SentMark{RuleID: givenUpRule(it), Day: it.Day}]
	}), nil
}

func (n *givenUpNotifier) warn(msg string, err error) {
	n.log.Warn(msg, "component", "ot", "class", errorClass(err), "err", causeText(err))
}

// startGivenUpNotices runs the notice over the ledger of dsn, at once and every givenUpEvery, until stop. Without the
// deps or when the ledger is not opened, which is logged, there is no notice.
func startGivenUpNotices(ctx context.Context, a *app, clk clockwork.Clock, dsn string, sent store.SentStore,
	sender notify.Sender,
) (stop func()) {
	d, ok := a.deps.ext[extGivenUp].(givenUpDeps)
	if !ok {
		return func() {}
	}
	items, err := d.open(ctx, dsn)
	if err != nil {
		a.log.Warn("given up notice not started: ledger not opened", "component", "ot", "status", "failed", "err", causeText(err))
		return func() {}
	}
	n := &givenUpNotifier{items: items, sent: sent, sender: sender, log: a.log,
		watch: func() []jobs.WatchEntry { return pageWatch(a) }}
	ctx, cancel := context.WithCancel(ctx)
	t := clk.NewTicker(givenUpEvery)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer t.Stop()
		for ctx.Err() == nil {
			n.safePass(ctx, clk)
			select {
			case <-ctx.Done():
			case <-t.Chan():
			}
		}
	}()
	return func() {
		cancel()
		<-done
		_ = items.Close()
	}
}

// safePass is one pass under its own time limit; a panic is logged and does not leave it.
func (n *givenUpNotifier) safePass(ctx context.Context, clk clockwork.Clock) {
	defer func() {
		if recover() != nil {
			n.log.Error("given up notice panicked", "component", "ot", "class", "panic")
		}
	}()
	pctx, cancel := clockTimeout(ctx, clk, givenUpTimeout)
	defer cancel()
	n.pass(pctx)
}
