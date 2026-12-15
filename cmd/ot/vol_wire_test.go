package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

type fakeVol struct{}

func (fakeVol) VolPoints(context.Context, string, contracts.Day, contracts.Day) ([]vol.Point, error) {
	return nil, nil
}

func TestMarketStateConfigWiresVolReader(t *testing.T) {
	t.Parallel()
	// covers: A1
	rd := msReaders()
	rd.ext["vol_reader"] = vol.Reader(fakeVol{})
	c := marketStateConfig(msApp(t), rd)
	if _, ok := c.Vol.(fakeVol); !ok {
		t.Fatalf("Config.Vol = %v, want the reader of the site", c.Vol)
	}
}

func TestVolReaderAbsentLeavesNilInterface(t *testing.T) {
	t.Parallel()
	c := marketStateConfig(msApp(t), msReaders())
	if c.Vol != nil {
		t.Fatalf("Config.Vol = %v, want nil interface", c.Vol)
	}
}

func TestMacroPageConfigWiresVolReader(t *testing.T) {
	t.Parallel()
	// covers: A1
	c := macroGapsConfig(time.UTC, "dev", nil, nil, nil, nil, fakeVol{}, nil, nil)
	if _, ok := c.Vol.(fakeVol); !ok {
		t.Fatalf("Config.Vol = %v, want the reader", c.Vol)
	}
	if got := macroGapsConfig(time.UTC, "dev", nil, nil, nil, nil, nil, nil, nil); got.Vol != nil {
		t.Fatalf("Config.Vol = %v, want nil interface", got.Vol)
	}
}

func TestVolReaderAbsentWithoutDSN(t *testing.T) {
	t.Parallel()
	if r := openVolReader(t.Context(), "", func(io.Closer, error) bool { return true }); r != nil {
		t.Fatalf("reader = %v, want nil interface", r)
	}
}
