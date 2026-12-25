package main

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
)

// The read-only address for the navigation: only the level of the completion block, kept for a minute.

const (
	siteDataHealthLevelRoute = siteDataHealthRoute + "/level"
	levelKept                = time.Minute
)

// levelCache is the last level of the site and when it was judged.
type levelCache struct {
	mu    sync.Mutex
	level string
	at    time.Time
}

func init() {
	registerPage(pageFamily{route: siteDataHealthLevelRoute, build: buildDataHealthLevel})
}

// buildDataHealthLevel answers {"level": ok, warn or down}. A block that cannot be read says warn: it is not known to
// be complete.
func buildDataHealthLevel(ctx context.Context, a *app, clk clock.Clock, _ string, rd siteReaders) ([]byte, error) {
	c := &a.healthLevel
	c.mu.Lock()
	defer c.mu.Unlock()
	now := clk.Now().UTC()
	if c.level == "" || now.Sub(c.at) >= levelKept {
		today, err := dayOrDefault(clk, "")
		if err != nil {
			return nil, err
		}
		c.level, c.at = data_health_page.LevelWarn, now
		completion, err := data_health_page.CompletionOf(ctx, dataHealthInput(ctx, a, now, today, rd))
		switch {
		case err != nil:
			a.log.Warn("data health level not read", "component", "ot", "status", "failed", "err", causeText(err))
		case completion != nil:
			c.level = completion.Block.Level
		}
	}
	return json.Marshal(map[string]string{"level": c.level})
}
