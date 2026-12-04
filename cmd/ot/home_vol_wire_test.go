package main

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/home_market"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

type fakeHomeVol struct{}

func (fakeHomeVol) VolPoints(context.Context, string, contracts.Day, contracts.Day) ([]vol.Point, error) {
	return nil, nil
}

// covers: A1
func TestHomeMarketConfigWiresVolReader(t *testing.T) {
	t.Parallel()
	rd := siteReaders{ext: map[string]any{siteVolKey: vol.Reader(fakeHomeVol{})}}
	mc, err := homeMarketConfig(context.Background(), home_market.Config{}, rd)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := mc.Vol.(fakeHomeVol); !ok {
		t.Fatalf("Config.Vol = %#v, want the vol reader of the site", mc.Vol)
	}
}
