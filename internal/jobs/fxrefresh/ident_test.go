package fxrefresh

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A1
func TestSourceIdentifiersFromTable(t *testing.T) {
	t.Parallel()
	src := &fakeSource{pts: []contracts.SeriesPoint{fpt("2026-11-06", new(152.2))}}
	st := &memFx{fred: map[string]string{"USD.JPY": "SERIES_FROM_TABLE"}}
	j := withSource(t, &fakeHistory{bars: []broker.Bar{mkbar("2026-11-09", "153.2150")}}, st, src)
	if res := j.Run(context.Background(), runDay, usdjpy); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(src.plans) != 1 || len(src.plans[0].SeriesIDs) != 1 || src.plans[0].SeriesIDs[0] != "SERIES_FROM_TABLE" {
		t.Fatalf("plans %+v", src.plans)
	}
}

// covers: A2
func TestMissingIdentifierRecordsReason(t *testing.T) {
	t.Parallel()
	src := &fakeSource{}
	st := &memFx{fred: map[string]string{}}
	var buf bytes.Buffer
	j := withSource(t, &fakeHistory{}, st, src)
	j.(*job).log = slog.New(slog.NewTextHandler(&buf, nil))
	j.Run(context.Background(), runDay, usdjpy)
	if len(src.plans) != 0 {
		t.Fatalf("asked the source without an identifier: %+v", src.plans)
	}
	if out := buf.String(); !strings.Contains(out, "no identifier") || !strings.Contains(out, "USD.JPY") {
		t.Fatalf("reason not logged: %q", out)
	}
}
