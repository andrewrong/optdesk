package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/sources/yfinance"
)

// Design: docs/design/base-data-page.md#23.

// barSources is the registry of bar sources by the id of the manifest's [source] table; a new source adds one line.
var barSources = map[string]barSourceFunc{
	"yfinance": barSourceYfinance,
}

// barSourceFunc builds a bar source that asks pyside on the Unix socket at socketPath. Nothing is dialed by it.
type barSourceFunc func(socketPath string) (sources.BarSource, error)

// barSourceYfinance is the yfinance source over the RefBarsService of pyside.
func barSourceYfinance(socketPath string) (sources.BarSource, error) {
	return yfinance.New(newBarsCall(socketPath), sources.BarConfig{})
}

// barSource builds the bar source of the registry entry id over the pyside socket. An id the registry lacks is an
// error that names it and lists the known ids.
func (f jobFactory) barSource(id string) (sources.BarSource, error) {
	return f.barSourceIn(barSources, id)
}

// barSourceIn is barSource over the registry reg; a test passes its own.
func (f jobFactory) barSourceIn(reg map[string]barSourceFunc, id string) (sources.BarSource, error) {
	build, ok := reg[id]
	if !ok {
		known := make([]string, 0, len(reg))
		for k := range reg {
			known = append(known, k)
		}
		sort.Strings(known)
		return nil, fmt.Errorf("recon_bars: unknown bar source id %q, known ids: %s", id, strings.Join(known, ", "))
	}
	return build(f.calendarSocket)
}
