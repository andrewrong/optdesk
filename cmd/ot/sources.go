package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/sourceorder"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/barpg"
)

// Design: docs/design/source-order.md.

const (
	// envSourcesFile names the source order file; without it the file is sourcesFileName in $OT_HOME.
	envSourcesFile  = "OT_SOURCES_FILE"
	sourcesFileName = "sources.toml"
)

// errSourceOrder is the start refusal when the source order file cannot be loaded; the reason follows it.
var errSourceOrder = errors.New("source order file cannot be loaded")

// loadSourceOrder reads the source order file: $OT_SOURCES_FILE, else $OT_HOME/sources.toml. A missing file is the
// default order; an invalid one is an error that wraps errSourceOrder and says why. The demo profile reads no file.
func (a *app) loadSourceOrder() (sourceorder.Config, error) {
	if a.profile.Name == "demo" {
		return sourceorder.Default(), nil
	}
	path := a.getenv(envSourcesFile)
	if path == "" {
		home := a.getenv("OT_HOME")
		if home == "" {
			return sourceorder.Default(), nil
		}
		path = filepath.Join(home, sourcesFileName)
	}
	c, err := sourceorder.Load(path)
	if err != nil {
		return sourceorder.Config{}, fmt.Errorf("%w: %w", errSourceOrder, err)
	}
	return c, nil
}

// withBarOrder gives the bar store the write priority of the source order; a store of another kind is left as it is.
func withBarOrder(s bar.BarStore, c sourceorder.Config) bar.BarStore {
	if ps, ok := s.(*barpg.Store); ok {
		return ps.WithSourceOrder(c)
	}
	return s
}

// barStoreOf is the bar store the jobs are built over: the store with the write priority, or for `ot sources check` the
// one that keeps its writes in memory.
func (f jobFactory) barStoreOf(s bar.BarStore) bar.BarStore {
	s = withBarOrder(s, f.order)
	if f.capture == nil {
		return s
	}
	return f.capture.barStore(s)
}

// routerRank is the rank a source router is built with: the entries of the series_point default order that the
// router has an adapter for.
func routerRank(c sourceorder.Config, have ...string) []string {
	var rank []string
	for _, s := range c.Fetch("series_point", "default") {
		if slices.Contains(have, s) {
			rank = append(rank, s)
		}
	}
	return rank
}

func init() { register("sources", runSources) }

// runSources is `ot sources show`: where the order came from, then each dataset's order and the write priority.
func runSources(a *app, args []string) error {
	if len(args) > 0 && args[0] == "check" {
		return runSourcesCheck(a, args[1:])
	}
	if len(args) != 1 || args[0] != "show" {
		return errors.New("usage: ot sources show | ot sources check <dataset> <day> [--subject <id>]")
	}
	c, err := a.loadSourceOrder()
	if err != nil {
		return err
	}
	origin := c.Origin()
	if origin == "default" {
		origin = "default (compiled into the program; no file at " + a.sourcesPath() + ")"
	}
	fmt.Fprintf(a.stdout, "source order: %s\n%s\n", origin, strings.Join(c.Lines(), "\n"))
	return a.printSourceIdentifiers(context.Background(), a.stdout)
}

// sourcesPath is the file loadSourceOrder reads.
func (a *app) sourcesPath() string {
	if p := a.getenv(envSourcesFile); p != "" {
		return p
	}
	return filepath.Join(a.getenv("OT_HOME"), sourcesFileName)
}
