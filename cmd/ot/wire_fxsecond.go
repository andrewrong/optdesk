package main

import (
	"log/slog"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sourceorder"
	"github.com/andrewrong/optdesk/internal/sources"
)

// Design: docs/design/source-rank.md#6 source-rank-wire.

// attachFxSecondary attaches the FRED source to an fx_refresh job (fxrefresh.AttachSecondary); a fake job is left alone.
var attachFxSecondary fxrefresh.AttachSecondaryFunc = fxrefresh.AttachSecondary

// withFxSecondary attaches src, the FRED source of the factory, to j when a FRED key is set: without a key src is
// the noKeySource stand-in and j stays as built.
func withFxSecondary(j contracts.Job, src sources.Source, order sourceorder.Config) contracts.Job {
	if _, none := src.(noKeySource); !none && src != nil {
		attachFxSecondary(j, fredAsAdapterSource(src, order))
	}
	return j
}

// fredAsAdapterSource puts the FRED client behind the adapter interface: the fill asks the adapter, never the client.
func fredAsAdapterSource(src sources.Source, order sourceorder.Config) sources.Source {
	r, err := shared.NewRouter(slog.Default(), map[string]sources.Adapter{"fred": shared.NewFREDAdapter(src, nil)}, routerRank(order, "fred"), nil)
	if err != nil {
		return nil
	}
	return shared.SeriesSource(r)
}
