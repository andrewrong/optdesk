package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

type stubFX struct{ bar.FxRateReader }

func (stubFX) LatestFxRate(context.Context, string, contracts.Day) (contracts.FxRate, bool, error) {
	return contracts.FxRate{}, false, nil
}

// covers: A4
func TestCandidatesWireFX(t *testing.T) {
	t.Parallel()
	fx := stubFX{}
	cfg := candidatesConfig(time.UTC, "r", "b", "candidates", candidateReaders{FX: fx})
	if cfg.FX != bar.FxRateReader(fx) {
		t.Fatal("the candidates page config has not the FX reader of the site")
	}
	if bare := candidatesConfig(time.UTC, "r", "b", "candidates", candidateReaders{}); bare.FX != nil {
		t.Fatal("config has an FX reader without one")
	}
}
