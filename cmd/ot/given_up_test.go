package main

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// GivenUp makes the ledger in memory the reader of the notice.
func (s *wlItems) GivenUp(context.Context) ([]workitem.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workitem.Item
	for _, it := range s.items {
		if it.State == workitem.StateGivenUp {
			out = append(out, it)
		}
	}
	return out, nil
}

// guNotifier is the notice of one process over the ledger, the marks and the sender.
func guNotifier(items *wlItems, sent store.SentStore, sender *textSender, watch []jobs.WatchEntry) *givenUpNotifier {
	return &givenUpNotifier{items: items, sent: sent, sender: sender, log: slog.New(slog.DiscardHandler),
		watch: func() []jobs.WatchEntry { return watch }}
}

func TestGivenUpItemNotifiedOnce(t *testing.T) {
	t.Parallel()
	// covers: A1
	lacking := fwSubject(fwConID)
	w := newBW(t, wlWithout(lacking, fwDue))
	w.cal.last = fwDue
	w.source.down[w.symbol(lacking)] = true
	w.start(t)
	w.turn(t)
	for _, wait := range []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour} {
		w.later(t, wait)
	}
	sender := &textSender{}
	n := guNotifier(w.items, &memSent{}, sender, w.entries)

	n.pass(t.Context())
	n.pass(t.Context())

	if len(sender.texts) != 1 {
		t.Fatalf("%d messages, want 1: %q", len(sender.texts), sender.texts)
	}
	reason := w.items.of(barsDataset, lacking, fwDue).SourceReply
	for _, want := range []string{"股票日线", w.symbol(lacking), string(fwDue), reason, "/data-health"} {
		if want == "" || !strings.Contains(sender.texts[0], want) {
			t.Errorf("message lacks %q: %s", want, sender.texts[0])
		}
	}
}

func TestWaitingRetryIsSilent(t *testing.T) {
	t.Parallel()
	// covers: A4
	lacking := fwSubject(fwConID)
	w := newBW(t, wlWithout(lacking, fwDue))
	w.cal.last = fwDue
	w.source.down[w.symbol(lacking)] = true
	w.start(t)
	w.turn(t)
	sender := &textSender{}
	n := guNotifier(w.items, &memSent{}, sender, w.entries)
	for _, wait := range []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour} {
		if it := w.items.of(barsDataset, lacking, fwDue); it.State != workitem.StateRetry {
			t.Fatalf("item %+v, want waiting for a retry", it)
		}
		n.pass(t.Context())
		if len(sender.texts) != 0 {
			t.Fatalf("message while waiting: %q", sender.texts)
		}
		w.later(t, wait)
	}

	n.pass(t.Context())

	if len(sender.texts) != 1 {
		t.Fatalf("%d messages after giving up, want 1: %q", len(sender.texts), sender.texts)
	}
}

// guItems is a ledger with one given up bar of each day, and the items of extra.
func guItems(days []contracts.Day, extra ...workitem.Item) *wlItems {
	s := &wlItems{items: map[workitem.Key]workitem.Item{}}
	for _, d := range days {
		it := workitem.Item{DatasetID: barsDataset, SubjectKey: "stock:SPY", Day: d,
			State: workitem.StateGivenUp, Attempts: 4, LastTryAt: fwNow, SourceReply: "no answer"}
		s.items[it.Key] = it
	}
	for _, it := range extra {
		s.items[it.Key] = it
	}
	return s
}

func TestGivenUpItemsMergedIntoOneMessage(t *testing.T) {
	t.Parallel()
	// covers: A2
	days := []contracts.Day{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18", "2026-12-21", "2026-12-22"}
	sender := &textSender{}

	guNotifier(guItems(days), &memSent{}, sender, nil).pass(t.Context())

	if len(sender.texts) != 1 {
		t.Fatalf("%d messages, want 1: %q", len(sender.texts), sender.texts)
	}
	text := sender.texts[0]
	if got := strings.Count(text, "stock:SPY"); got != 5 {
		t.Errorf("%d items listed, want 5: %s", got, text)
	}
	if !strings.Contains(text, "另有 2 项") {
		t.Errorf("the rest is not counted: %s", text)
	}
}

func TestGivenUpNotNotifiedAgainAfterRestart(t *testing.T) {
	t.Parallel()
	// covers: A3
	days := []contracts.Day{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18", "2026-12-21", "2026-12-22"}
	items, sent, sender := guItems(days), &memSent{}, &textSender{}
	guNotifier(items, sent, sender, nil).pass(t.Context())

	// A new process over the same stores: also the two items that were only counted are said.
	guNotifier(items, sent, sender, nil).pass(t.Context())

	if len(sender.texts) != 1 {
		t.Fatalf("%d messages, want 1: %q", len(sender.texts), sender.texts)
	}

	// Asked once more by hand and given up again: said again, that item only.
	key := workitem.Key{DatasetID: barsDataset, SubjectKey: "stock:SPY", Day: "2026-12-14"}
	it := workitem.Reask(items.of(barsDataset, "stock:SPY", "2026-12-14"), fwNow)
	for i := range 4 {
		it = workitem.Decide(it, workitem.Facts{Now: fwNow.Add(time.Duration(i+1) * 30 * time.Hour),
			Outcome: workitem.OutcomeFailed, Reply: "still no answer"}).Item
	}
	items.items[key] = it
	guNotifier(items, sent, sender, nil).pass(t.Context())

	if len(sender.texts) != 2 || !strings.Contains(sender.texts[1], "已放弃 1 项") || !strings.Contains(sender.texts[1], "2026-12-14") {
		t.Fatalf("messages after the second give up: %q", sender.texts)
	}
}
