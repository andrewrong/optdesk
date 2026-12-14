package macro_page

import (
	"context"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/store"
)

// NewPage is the macro_page page for c. It keeps a copy of c, so changing the
// Indicators slice of c afterwards does not change the page.
func NewPage(c Config) pages.Page {
	c.Indicators = slices.Clone(c.Indicators)
	schema := "page.macro_page.v1"
	if c.Liquidity != nil {
		schema = "page.macro_page.v2"
	}
	if c.Liquidity != nil && c.Views != nil {
		schema = "page.macro_page.v3"
	}
	return pages.Page{
		Meta: pages.Meta{Name: "macro_page", Schema: schema},
		Build: func(ctx context.Context, r store.SeriesReader, day contracts.Day, generatedAt time.Time) ([]byte, error) {
			return Build(ctx, r, c, day, generatedAt)
		},
	}
}
