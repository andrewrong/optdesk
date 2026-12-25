package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/compute/optionledger"
	"github.com/andrewrong/optdesk/internal/compute/optionstruct"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

type riskAAAIDs struct{}

func (riskAAAIDs) StockIDs(context.Context, []string) ([]store.InstrumentName, error) {
	return []store.InstrumentName{{InstrumentID: 2080, Type: "stock", Name: "AAA"}}, nil
}

// riskAAABars has one close of 25 on 2026-11-05.
type riskAAABars struct{ bar.PriceBarReader }

func (riskAAABars) PriceBars(context.Context, int64, string, contracts.Day, contracts.Day) ([]contracts.PriceBar, error) {
	at := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	return []contracts.PriceBar{{SessionDay: types.SerializableDate{Time: at}, Close: "25"}}, nil
}

// covers: A6
func TestRiskPageWiredWithStockCloses(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "OT_UNUSED=1\n")
	var asked []string
	rd := riskReaders(&asked)
	rd.bars = riskAAABars{}
	rd.ext = map[string]any{siteMarketStateIDsKey: market_state_page.StockIDReader(riskAAAIDs{})}
	h := siteHandler(a, householdClock, "2026-11-05", rd, echoHandler, http.NotFoundHandler())
	rec := companiesGet(t, h, http.MethodGet, "/"+siteRiskRoute)
	// 10 shares of AAA at the close 25, no option of it anywhere.
	if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, "$250.00") {
		t.Fatalf("%d %s", rec.Code, body)
	}
}

// covers: A4
func TestRiskPageWiredWithClosedLegs(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "OT_UNUSED=1\n")
	a.deps.loadFlexFile = func(string) (sources.FlexFile, error) {
		return sources.FlexFile{Logins: []sources.FlexLogin{{Name: "main", TradeQueries: []string{"1"}, Required: true}}}, nil
	}
	rd := siteReaders{
		optionLedger: closedLedger{}, noticeAccount: closedAccount{}, sessions: closedSessions{},
		ledgers: optionledger.New, structures: optionstruct.New, aliases: []string{"main"},
	}
	body, err := buildRisk(t.Context(), a, fakeClock{time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)}, "2026-12-25", rd)
	if err != nil || !strings.Contains(string(body), "疑似已平仓 2 条") {
		t.Fatalf("%v %s", err, body)
	}
}
