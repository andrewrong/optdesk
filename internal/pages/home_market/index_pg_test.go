//go:build pg

package home_market_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/home_market"
	"github.com/andrewrong/optdesk/internal/store/barpg"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

const spxConID = 416904

// lagSeries is a FRED series reader whose SP500 stops two days before the IBKR bars.
type lagSeries struct{}

func (lagSeries) SeriesPoints(_ context.Context, id string, _, _ contracts.Day) ([]contracts.SeriesPoint, error) {
	if id != "SP500" {
		return nil, nil
	}
	v := 4000.0
	d := types.SerializableDate{Time: time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)}
	return []contracts.SeriesPoint{{ObservationDate: d, RealtimeStart: d, Value: &v}}, nil
}

func spxBar(day, closeText string) contracts.PriceBar {
	d, _ := time.Parse(time.DateOnly, day)
	return contracts.PriceBar{
		InstrumentID: spxConID, Open: closeText, High: closeText, Low: closeText, Close: closeText,
		Currency: "USD", ReceivedAt: time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC),
		SessionDay: types.SerializableDate{Time: d}, Basis: "trades", Source: "ibkr", AdjustEpoch: 1,
	}
}

// covers: A5
func TestMarketIndexReadsPriceBar(t *testing.T) {
	ctx := context.Background()
	name := pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_w_bar"},
		"0021_bars.sql", "0039_fx_rate_repair.sql", "0041_price_bar_repair.sql", "0050_fx_rate_source.sql",
		"0064_price_bar_source.sql", "0079_fx_rate_quoted_at.sql")
	st, err := barpg.Open(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.InsertPriceBars(ctx, []contracts.PriceBar{
		spxBar("2026-11-04", "5000.00"), spxBar("2026-11-05", "5010.50"), spxBar("2026-11-06", "5021.00"),
	}); err != nil {
		t.Fatal(err)
	}
	cfg := home_market.Config{
		RunID: "run-1", BuildID: "build-1", Scope: "home", Zone: time.UTC,
		Readings: func(context.Context, string, string, string, contracts.Day, contracts.Day) ([]contracts.ReadingRecord, error) {
			return nil, nil
		},
		Bars: st, IndexIDs: map[string]int64{"SPX": spxConID},
	}
	b, err := home_market.Build(ctx, cfg, lagSeries{}, "2026-11-06", time.Date(2026, 11, 6, 21, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Card struct {
			Chart struct {
				Points []struct {
					Label string      `json:"label"`
					Close json.Number `json:"close"`
				} `json:"points"`
				EndLabels []string `json:"end_labels"`
			} `json:"chart"`
		} `json:"card"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	ch := doc.Card.Chart
	if len(ch.Points) != 3 || ch.Points[2].Label != "11-06" || ch.Points[2].Close.String() != "5021.00" {
		t.Errorf("chart points = %+v, want the three IBKR bars ending 11-06", ch.Points)
	}
	if len(ch.EndLabels) != 2 || ch.EndLabels[1] != "11-06" {
		t.Errorf("end labels = %v", ch.EndLabels)
	}
}
