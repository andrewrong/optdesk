package optionopen

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestKeyEndLogsTheTimeSplit(t *testing.T) {
	t.Parallel()
	s := seed(1, 2)
	b := newFake(100)
	b.step = 2 * time.Second // the fake clock moves 2 s in every broker call
	var buf bytes.Buffer
	j, err := NewPull(PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk,
		Log: slog.New(slog.NewTextHandler(&buf, nil))})
	if err != nil {
		t.Fatal(err)
	}
	if res := runAll(t, j); res.Err != nil {
		t.Fatal(res.Err)
	}
	var line string
	for l := range strings.SplitSeq(buf.String(), "\n") {
		if strings.Contains(l, "option_open key timing") {
			line = l
		}
	}
	if line == "" {
		t.Fatalf("no timing line in %q", buf.String())
	}
	// spot, its refresh, one option call and the spot at the group end: four calls of 2 s; no other time passes.
	for _, want := range []string{"key=batch-001", "wait_ms=0", "quote_ms=8000", "write_ms=0", "total_ms=8000"} {
		if !strings.Contains(line, want) {
			t.Errorf("line %q lacks %q", line, want)
		}
	}
}
