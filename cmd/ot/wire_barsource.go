package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/sources/yfinance"
)

// Design: docs/design/base-data-page.md#23.

// barSources is the registry of bar sources by the id of the manifest's [source] table; a new source adds one line.
var barSources = map[string]sources.NewBarSourceFunc{
	"yfinance": yfinance.New,
}

// refbarsCommand is the command of the bar source up to the arguments the source adds:
// `uv run --locked --project <project> python -m optdesk.refbars`.
func refbarsCommand(uv, project string) []string {
	return []string{uv, "run", "--locked", "--project", project, "python", "-m", "optdesk.refbars"}
}

// envRefbarsUV and envRefbarsProject name the optional lines of .env that set the uv program and the pyside project
// directory of the refbars command (recon_bars and the bars_refresh fallback).
const (
	envRefbarsUV      = "OT_REFBARS_UV"
	envRefbarsProject = "OT_REFBARS_PROJECT"
)

// errNoRefbarsProject is the error of a pyside project directory without pyproject.toml.
var errNoRefbarsProject = errors.New("the pyside project has no pyproject.toml, set the line " + envRefbarsProject + " or run ot from the checkout")

// hasRefbarsProject tells whether dir holds the pyproject.toml of the refbars command; a package variable so that
// the tests, whose working directory has no pyside directory, can stand in for the checkout.
var hasRefbarsProject = func(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "pyproject.toml"))
	return err == nil
}

// refbarsProjectDir returns the absolute pyside project directory: the line OT_REFBARS_PROJECT, or pyside under the
// working directory of ot. It fails with errNoRefbarsProject when the directory holds no pyproject.toml.
func (f jobFactory) refbarsProjectDir() (string, error) {
	dir := f.project
	if dir == "" {
		dir = "pyside"
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve the project directory failed, set %s: %w", envRefbarsProject, err)
	}
	if !hasRefbarsProject(dir) {
		return "", errNoRefbarsProject
	}
	return dir, nil
}

// barSource builds the bar source of the registry entry id over the uv program and the pyside project directory of
// the refbars command. An id the registry lacks is an error that names it and lists the known ids.
func (f jobFactory) barSource(id string) (sources.BarSource, error) {
	return f.barSourceIn(barSources, id)
}

// barSourceIn is barSource over the registry reg; a test passes its own.
func (f jobFactory) barSourceIn(reg map[string]sources.NewBarSourceFunc, id string) (sources.BarSource, error) {
	build, ok := reg[id]
	if !ok {
		known := make([]string, 0, len(reg))
		for k := range reg {
			known = append(known, k)
		}
		sort.Strings(known)
		return nil, fmt.Errorf("recon_bars: unknown bar source id %q, known ids: %s", id, strings.Join(known, ", "))
	}
	uv := f.uv
	if uv == "" {
		uv = "uv"
	}
	dir, err := f.refbarsProjectDir()
	if err != nil {
		return nil, err
	}
	return build(sources.BarConfig{Command: refbarsCommand(uv, dir)})
}
