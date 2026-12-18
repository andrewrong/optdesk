package optioncandidates

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optioncandapi"
	"github.com/andrewrong/optdesk/internal/jobs"
)

// paramRule records the params of each EvaluateIn call.
type paramRule struct {
	*jpEnv
	params []compute.CandidateParams
}

func (r *paramRule) EvaluateIn(in optioncandapi.CurrencyInput, p compute.CandidateParams) []compute.Candidate {
	r.params = append(r.params, p)
	return r.jpEnv.EvaluateIn(in, p)
}

func runJPWith(t *testing.T, over ParamOverridesFunc) (compute.CandidateParams, string) {
	t.Helper()
	e := loadJP(t)
	rule := &paramRule{jpEnv: e}
	st := e.stores()
	st.Overrides = over
	var buf bytes.Buffer
	st.log = slog.New(slog.NewTextHandler(&buf, nil))
	j, err := NewJP(st, rule, []jobs.WatchEntry{jpEntry("7203", "jp:7203")}, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), e.day, nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(rule.params) == 0 {
		t.Fatal("the rule was not called")
	}
	return rule.params[0], buf.String()
}

// covers: A1
func TestJPRunUsesStoredWindow(t *testing.T) {
	t.Parallel()
	var gotScope string
	p, _ := runJPWith(t, func(_ context.Context, _ time.Time, scope string) (map[string]string, error) {
		gotScope = scope
		return map[string]string{"max_dte": "40", "min_dte": "25", "max_spread": "0.2", "put_delta_max": "0.25"}, nil
	})
	if gotScope != "short_put.jp" {
		t.Fatalf("scope %q", gotScope)
	}
	if p.MaxDTE != 40 || p.MinDTE != 25 || p.MaxSpread != "0.2" || p.PutDeltaMax != "0.25" {
		t.Fatalf("params %+v", p)
	}
}

// covers: A2
func TestSettingsFallbackToToml(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		over ParamOverridesFunc
	}{
		{"read error", func(context.Context, time.Time, string) (map[string]string, error) { return nil, errors.New("down") }},
		{"min above max", func(context.Context, time.Time, string) (map[string]string, error) {
			return map[string]string{"min_dte": "50", "max_dte": "40", "put_delta_max": "0.25"}, nil
		}},
		{"not a number", func(context.Context, time.Time, string) (map[string]string, error) {
			return map[string]string{"max_dte": "abc", "put_delta_max": "0.25"}, nil
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p, logs := runJPWith(t, c.over)
			if p.MinDTE != 21 || p.MaxDTE != 60 || p.PutDeltaMax != "" {
				t.Fatalf("params %+v, want the toml ones", p)
			}
			if !strings.Contains(logs, "status=degraded") {
				t.Fatalf("log %q", logs)
			}
		})
	}
}

// TestJPRowsCarrySettingsVersion: the JP job takes WithSettingsVersion and stamps the version of the run on its rows.
func TestJPRowsCarrySettingsVersion(t *testing.T) {
	t.Parallel()
	e := loadJP(t)
	j, err := WithSettingsVersion(e.build(t, jpEntry("7203", "jp:7203")), func(context.Context, time.Time) (int64, error) { return 11, nil })
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), e.day, nil); res.Err != nil || res.Returned == 0 {
		t.Fatalf("run %+v", res)
	}
	for _, r := range e.written {
		if r.SettingsVersion == nil || *r.SettingsVersion != 11 {
			t.Fatalf("row %d settings version %v", r.InstrumentID, r.SettingsVersion)
		}
	}
}
