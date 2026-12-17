package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/option_notices_page"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/mark"
)

// marginSourcesEnv names the setting of the margin source of each alias: "alias=source,alias=source" with the
// sources real, estimate and cash.
const marginSourcesEnv = "OT_MARGIN_SOURCES"

// The margin sources of an alias.
const (
	marginReal     = "real"
	marginEstimate = "estimate"
	marginCash     = "cash"
)

// closeLookbackDays is how many days before the build day a close is looked for.
const closeLookbackDays = 10

// noticeMargin is what the notices page needs for the margin rule: the source of each alias and the closes reader.
type noticeMargin struct {
	sources map[string]string
	closes  option_notices_page.CloseReader
	marks   mark.Reader
	fx      bar.FxRateReader
}

// marginSources reads the margin source of each alias from the setting raw.
// The main alias is real and every other alias cash unless the setting names it; a name that is no alias
// of the book or a source that is none of the three is ignored.
func marginSources(raw, main string, aliases []string) map[string]string {
	out := map[string]string{}
	for _, al := range aliases {
		out[al] = marginCash
		if al == main {
			out[al] = marginReal
		}
	}
	for item := range strings.SplitSeq(raw, ",") {
		name, src, ok := strings.Cut(strings.TrimSpace(item), "=")
		name, src = strings.TrimSpace(name), strings.TrimSpace(src)
		if _, known := out[name]; !ok || !known {
			continue
		}
		if src == marginReal || src == marginEstimate || src == marginCash {
			out[name] = src
		}
	}
	return out
}

// closeIDs resolves a symbol to its instrument.
type closeIDs interface {
	ID(ctx context.Context, symbol string) (id int64, ok bool, err error)
}

// barCloses gives the latest stored close of each symbol.
type barCloses struct {
	ids  closeIDs
	bars bar.PriceBarReader
}

// Closes gives, for each symbol with a stored trades close on or before day within closeLookbackDays, its latest
// one; a symbol that does not resolve or has no bar is left out.
func (b barCloses) Closes(ctx context.Context, symbols []string, day contracts.Day) ([]compute.NoticeClose, error) {
	end, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return nil, fmt.Errorf("closes: bad day %q: %w", day, err)
	}
	from := contracts.Day(end.AddDate(0, 0, -closeLookbackDays).Format(dayLayout))
	out := []compute.NoticeClose{}
	for _, s := range symbols {
		id, ok, err := b.ids.ID(ctx, s)
		if err != nil {
			return nil, fmt.Errorf("closes: resolve %s: %w", s, err)
		}
		if !ok {
			continue
		}
		rows, err := b.bars.PriceBars(ctx, id, basisTrades, from, day)
		if err != nil {
			return nil, fmt.Errorf("closes: read bars of %s: %w", s, err)
		}
		for _, row := range slices.Backward(rows) {
			if row.Close != "" {
				out = append(out, compute.NoticeClose{Symbol: s, Price: row.Close})
				break
			}
		}
	}
	return out, nil
}

// noticeCloses is the closes reader of the notices page: nil without a symbol resolver or a bar reader.
func noticeCloses(a *app, rd siteReaders) option_notices_page.CloseReader {
	ids := homeResolver(a, rd)
	if ids == nil || rd.bars == nil {
		return nil
	}
	return barCloses{ids: ids, bars: rd.bars}
}
