package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// fromSpy notes the earliest day any series read starts at.
type fromSpy struct {
	liqSeries
	mu   *sync.Mutex
	from *contracts.Day
}

func (s fromSpy) SeriesPoints(ctx context.Context, id string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	s.mu.Lock()
	if *s.from == "" || from < *s.from {
		*s.from = from
	}
	s.mu.Unlock()
	return s.liqSeries.SeriesPoints(ctx, id, from, to)
}

func validateLiquidityPage(t *testing.T, b []byte) map[string]any {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	c.UseLoader(schemaFileLoader{})
	sch, err := c.Compile(dataHealthSchemaHost + "page.liquidity_page.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("schema: %v\n%.2000s", err, b)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// liquiditySiteRows is the state fixture with the credit and VIX series the fourth question draws.
func liquiditySiteRows() map[string]map[string]float64 {
	rows := liqStateRows()
	for _, id := range []string{"BAA10Y", "BAMLH0A0HYM2", "VIXCLS"} {
		rows[id] = map[string]float64{"2026-12-01": 2.0, "2026-12-02": 2.1, "2026-12-03": 2.2, "2026-12-09": 2.1}
	}
	return rows
}

// covers: A1
func TestLiquidityRouteServes(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "")
	a.profile.Zone = time.UTC
	var writes atomic.Int32
	var from contracts.Day
	rd := siteReaders{series: fromSpy{liqSeries: liqSeries{rows: liquiditySiteRows(), writes: &writes}, mu: &sync.Mutex{}, from: &from},
		macroEvents: fakeHomeEvents{}, sessions: liqSessions{}}
	clk := fakeClock{time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	h := siteHandler(a, clk, "2026-12-10", rd, echoHandler, http.NotFoundHandler())
	rec := companiesGet(t, h, http.MethodGet, "/liquidity")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	m := validateLiquidityPage(t, rec.Body.Bytes())
	if m["schema"] != "liquidity_page" || m["day"] != "2026-12-10" {
		t.Fatalf("schema %v day %v", m["schema"], m["day"])
	}
	if from != "2000-01-01" {
		t.Errorf("history read from %q, want 2000-01-01", from)
	}
}

func TestLiquidityRouteWithoutReader(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "")
	a.profile.Zone = time.UTC
	clk := fakeClock{time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	h := siteHandler(a, clk, "2026-12-10", siteReaders{}, echoHandler, http.NotFoundHandler())
	if rec := companiesGet(t, h, http.MethodGet, "/liquidity"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("%d, want 503", rec.Code)
	}
}

func TestServeMacroPageHasLiquidityCard(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "")
	a.profile.Zone = time.UTC
	var writes atomic.Int32
	rd := siteReaders{series: liqSeries{rows: liquiditySiteRows(), writes: &writes}, macroEvents: fakeHomeEvents{}, sessions: liqSessions{}}
	clk := fakeClock{time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	b, err := buildMacro(t.Context(), a, clk, "2026-12-10", rd)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Card struct {
			StateWord string `json:"state_word"`
			Headline  string `json:"headline"`
			Href      string `json:"href"`
		} `json:"liquidity_card"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.Card.StateWord == "" || m.Card.Headline == "" || m.Card.Href != "/liquidity" {
		t.Fatalf("liquidity_card = %+v", m.Card)
	}
}
