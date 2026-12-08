package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/dividend"
)

func failingCatalogDeps(err error) deps {
	var closed atomic.Int32
	d := computeStoresDeps(&closed)
	d.openOptionCatalog = func(context.Context, string) (store.OptionEodCatalogStore, error) { return nil, err }
	return d
}

func TestRunOncePagesFailureKeepsCause(t *testing.T) { // covers: A1
	t.Parallel()
	d := failingCatalogDeps(errors.New("connection refused by sentinel-host"))
	_, _, err := openComputeStores(context.Background(), slog.New(slog.DiscardHandler), d, runOnceConfig{pagesDSN: "p"}, nil)
	if err == nil || !strings.Contains(err.Error(), "open compute stores with OT_PG_DSN_PAGES failed") ||
		!strings.Contains(err.Error(), "connection refused by sentinel-host") {
		t.Fatalf("err %v", err)
	}
}

func TestRunOnceErrorRedactsDSN(t *testing.T) { // covers: A4
	t.Parallel()
	const dsn = "host=h user=sentinel-user password=sentinelpw9 dbname=db"
	d := failingCatalogDeps(errors.New("dial " + dsn + ": rejected password=sentinelpw9"))
	_, _, err := openComputeStores(context.Background(), slog.New(slog.DiscardHandler), d, runOnceConfig{pagesDSN: dsn}, nil)
	if err == nil || !strings.Contains(err.Error(), "dial") || strings.Contains(err.Error(), "sentinel-user") ||
		strings.Contains(err.Error(), "sentinelpw9") {
		t.Fatalf("err %v", err)
	}
}

func TestWireFailureWrapsCause(t *testing.T) { // covers: A2
	t.Parallel()
	d := newDivRig(t)
	cause := errors.New("events dial timeout")
	d.a.deps.openDividend = func(context.Context, string) (dividend.Store, error) { return nil, cause }
	err := runWired(d.a, []string{"--day", "2026-11-04"})
	if err == nil || !errors.Is(err, cause) || !strings.Contains(err.Error(), "open dividend store with") ||
		!strings.Contains(err.Error(), "events dial timeout") {
		t.Fatalf("err %v", err)
	}
}

func TestStrategyReplayFailureKeepsCause(t *testing.T) { // covers: A3
	t.Parallel()
	a, _ := testApp(t, "")
	a.deps.openOptionCatalog = func(context.Context, string) (store.OptionEodCatalogStore, error) {
		return nil, errors.New("relation catalog missing")
	}
	_, _, _, err := a.openReplayStores(context.Background(), map[string]string{})
	if err == nil || !strings.Contains(err.Error(), "open the stores with OT_PG_DSN_PAGES failed") ||
		!strings.Contains(err.Error(), "relation catalog missing") {
		t.Fatalf("err %v", err)
	}
}
