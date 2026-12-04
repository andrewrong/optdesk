package main

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/home_market"
)

func TestHomeMarketVolReaderAbsentLeavesNil(t *testing.T) {
	t.Parallel()
	mc, err := homeMarketConfig(context.Background(), home_market.Config{}, siteReaders{})
	if err != nil {
		t.Fatal(err)
	}
	if mc.Vol != nil {
		t.Fatalf("Config.Vol = %#v, want a nil interface", mc.Vol)
	}
}
