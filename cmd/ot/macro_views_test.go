package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

type failSessions struct{ liqSessions }

func (failSessions) SessionDays(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SessionDay, error) {
	return nil, errors.New("rd.session_day_r1 unreadable")
}

type macroViewRow struct {
	Key  string          `json:"key"`
	Text json.RawMessage `json:"text"`
}

type macroViewBody struct {
	Liquidity struct {
		Views []macroViewRow `json:"views"`
	} `json:"liquidity"`
}

func buildMacroViews(t *testing.T, sessions interface {
	SessionDays(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SessionDay, error)
}) (macroViewBody, []byte) {
	t.Helper()
	a, _ := testApp(t, "")
	a.profile.Zone = time.UTC
	var writes atomic.Int32
	rd := siteReaders{series: liqSeries{rows: liqStateRows(), writes: &writes}, macroEvents: fakeHomeEvents{}, sessions: sessions}
	clk := fakeClock{time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	b, err := buildMacro(t.Context(), a, clk, "2026-12-10", rd)
	if err != nil {
		t.Fatal(err)
	}
	var m macroViewBody
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m, b
}

func viewKeys(m macroViewBody) map[string]string {
	out := map[string]string{}
	for _, v := range m.Liquidity.Views {
		out[v.Key] = string(v.Text)
	}
	return out
}

func TestServeMacroPageHasLiquidityViews(t *testing.T) {
	t.Parallel()
	// covers: A1
	m, b := buildMacroViews(t, liqSessions{})
	if !json.Valid(b) || !contains(string(b), `"schema_version":4`) {
		t.Fatalf("not v4: %.300s", b)
	}
	got := viewKeys(m)
	for _, k := range []string{"level", "drain", "tightness"} {
		txt, ok := got[k]
		if !ok {
			t.Fatalf("row %s missing: %v", k, got)
		}
		if contains(txt, `"reason"`) {
			t.Errorf("row %s is a gap: %s", k, txt)
		}
	}
}

func TestServeMacroPageSessionReadFailsTightnessGap(t *testing.T) {
	t.Parallel()
	// covers: A2
	m, _ := buildMacroViews(t, failSessions{})
	got := viewKeys(m)
	if !contains(got["tightness"], `"reason"`) {
		t.Fatalf("tightness is not a gap: %v", got)
	}
	if contains(got["level"], `"reason"`) || contains(got["drain"], `"reason"`) {
		t.Fatalf("the rest of the page was hurt: %v", got)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
