package shared

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/sources"
)

// covers: A2
func TestMissingIdentifierRecordsReason(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	ib := NewIBKRAdapter(nil, nil, IdentifierMap{}, nil)
	r, err := NewRouter(newLogger(&buf), map[string]sources.Adapter{"ibkr": ib}, []string{"ibkr"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.Fetch(context.Background(), sources.SeriesRequest{Kind: sources.KindFX, Key: "USDJPY", From: "2026-12-01", To: "2026-12-03"})
	if !errors.Is(err, sources.ErrNotServed) {
		t.Fatalf("err = %v, want ErrNotServed", err)
	}
	out := buf.String()
	for _, want := range []string{"level=WARN", "USDJPY", "no identifier", "ibkr"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q lacks %q", out, want)
		}
	}
}
