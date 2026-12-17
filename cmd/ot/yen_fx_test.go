package main

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

type yenStubFX struct{ bar.FxRateReader }

func (yenStubFX) LatestFxRate(context.Context, string, contracts.Day) (contracts.FxRate, bool, error) {
	return contracts.FxRate{}, false, nil
}

// covers: A4
func TestYenPagesWireFX(t *testing.T) {
	t.Parallel()
	fx := yenStubFX{}
	rd := siteReaders{fx: fx}
	a, _ := testApp(t, "")

	if got := stockConfig(a, rd, "7203", nil).FX; got != bar.FxRateReader(fx) {
		t.Error("the stock page config has not the FX reader of the site")
	}
	if got := trackingReadersOf(rd).FX; got != bar.FxRateReader(fx) {
		t.Error("the tracking page readers have not the FX reader of the site")
	}
	var margin noticeMargin
	a.deps.optionNoticesPage = func(_ *time.Location, _, _, _, _ string, _ []string, _ store.AccountReader,
		_ store.CandidateReader, _ store.EarningsDateReader, _ store.SessionDayReader,
		_ compute.OptionNotices, _ compute.NoticeParams, m noticeMargin) pages.Page {
		margin = m
		return pages.Page{}
	}
	a.deps.newOptionNotices = func() compute.OptionNotices { return demoNoticeRule{} }
	a.deps.noticeParams = func() compute.NoticeParams { return compute.NoticeParams{} }
	if _, err := newNoticesPage(a, "r", noticesReadersOf(a, rd)); err != nil {
		t.Fatal(err)
	}
	if margin.fx != bar.FxRateReader(fx) {
		t.Error("the notices page has not the FX reader of the site")
	}
	if bare := trackingReadersOf(siteReaders{}); bare.FX != nil {
		t.Error("tracking readers have an FX reader without one")
	}
}
