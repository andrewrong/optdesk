package barsrefresh

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
)

func runUnderlying(t *testing.T, settingsID, tableID int64) (*fakeHistory, string) {
	t.Helper()
	book := &conBook{ids: map[string]int64{"stock:NVDA": tableID}}
	h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "10"))}
	j, err := newJob(&fixedBroker{id: 7777}, h, book, &memBars{}, &memBars{}, []jobs.WatchEntry{entry("cik:1", "NVDA", settingsID)}, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	j.(*job).log = slog.New(slog.NewTextHandler(&buf, nil))
	keys := []contracts.ExpectedKey{{DatasetID: "obs.price_bar", SubjectKey: "cik:1"}}
	if res := j.Run(context.Background(), runDay, keys); res.Err != nil {
		t.Fatal(res.Err)
	}
	return h, buf.String()
}

// covers: A3
func TestUnderlyingConIDMismatchFinding(t *testing.T) {
	t.Parallel()
	t.Run("different id: the table's id is fetched and one finding is logged", func(t *testing.T) {
		t.Parallel()
		h, logs := runUnderlying(t, 4999, 4001)
		if len(h.queries) == 0 || h.queries[0].Contract.ConID != 4001 {
			t.Fatalf("queries %+v", h.queries)
		}
		if n := strings.Count(logs, "underlying_conid_mismatch"); n != 1 {
			t.Fatalf("findings = %d in %q", n, logs)
		}
		if !strings.Contains(logs, "4999") || !strings.Contains(logs, "4001") {
			t.Fatalf("finding does not name both ids: %q", logs)
		}
	})
	t.Run("same id: no finding", func(t *testing.T) {
		t.Parallel()
		h, logs := runUnderlying(t, 4001, 4001)
		if len(h.queries) == 0 || h.queries[0].Contract.ConID != 4001 || strings.Contains(logs, "underlying_conid_mismatch") {
			t.Fatalf("queries %+v logs %q", h.queries, logs)
		}
	})
}
