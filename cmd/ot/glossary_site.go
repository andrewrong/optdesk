package main

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/glossary_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// The glossary page is static: it reads no store and no series.
const (
	glossaryRoute = "glossary"
	glossaryName  = "glossary_page"
)

func init() {
	registerPage(pageFamily{name: glossaryName, route: glossaryRoute, order: 200, build: buildGlossary, named: namedGlossary})
}

func buildGlossary(_ context.Context, _ *app, clk clock.Clock, _ string, _ siteReaders) ([]byte, error) {
	return glossary_page.Build(glossary_page.Input{RunID: "ot-serve", Now: clk.Now().UTC()})
}

func namedGlossary(_ context.Context, _ *app) (pages.Page, func(), error) {
	b := func(_ context.Context, _ store.SeriesReader, _ contracts.Day, now time.Time) ([]byte, error) {
		return glossary_page.Build(glossary_page.Input{RunID: "ot-page", Now: now.UTC()})
	}
	return pages.Page{Meta: pages.Meta{Name: glossaryName, Schema: "page.glossary_page.v1"}, Build: b}, func() {}, nil
}
