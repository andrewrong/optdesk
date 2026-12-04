package sched

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// tableView is an observation.Store whose View is the real SQL of observationpg over a database that holds only the
// rows of the tables named in tables ((subject, day) pairs); rd.observation_view_r1 holds nothing.
type tableView struct {
	tables map[string][][2]string
	asked  []string
}

func (v *tableView) rows(_ context.Context, sql, _, _ string) ([]presence.Row, error) {
	v.asked = append(v.asked, sql)
	for table, rows := range v.tables {
		if !strings.Contains(sql, table) {
			continue
		}
		out := make([]presence.Row, len(rows))
		for i, r := range rows {
			out[i] = presence.Row{Subject: r[0], Day: completeness.ObservationDay(r[1]), Source: "test", Value: "present"}
		}
		return out, nil
	}
	return nil, nil
}

func (v *tableView) View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	return presence.New(v.rows).View(ctx, dataset, subject, from, to)
}

func (v *tableView) Raw(context.Context, string, string, completeness.ObservationDay, completeness.ObservationDay) ([]completeness.Stored, error) {
	return nil, nil
}

func (v *tableView) WriteRaw(context.Context, []completeness.Stored) error { return nil }

func priceBarContract(subject string) completeness.Contract {
	return completeness.Contract{
		Dataset: "obs.price_bar", Currency: completeness.USD, Scope: completeness.ScopeMarket, Zone: completeness.ZoneDisplay,
		Expected: completeness.Expected{Calendar: completeness.WeekdayCalendar{}, Frequency: completeness.Daily, Start: "2025-11-24",
			Subjects: []completeness.Subject{{ID: subject}}},
		Fetch: completeness.Fetch{Source: "ibkr", Backfillable: true}, Class: completeness.ClassBars,
	}
}

// covers: A1
func TestCatchupPresenceFromPriceBarTable(t *testing.T) {
	t.Parallel()
	v := &tableView{tables: map[string][][2]string{
		"rd.price_bar_r1": {{"INTU", string(gapDay)}, {"stock:INTU", string(gapDay)}},
	}}
	for _, tc := range []struct {
		subject string
		want    string // "" = present, no gap
	}{
		{"INTU", ""},
		{"TSLA", gapExpired + "|pending"},
	} {
		t.Run(tc.subject, func(t *testing.T) {
			t.Parallel()
			gaps, err := reconcile.ContractGaps{Contracts: []completeness.Contract{priceBarContract(tc.subject)}, Store: v}.
				KeyStates(t.Context(), gapDay)
			if err != nil {
				t.Fatal(err)
			}
			var open []string
			for k, st := range gaps {
				if k.SubjectKey == tc.subject && string(st) != "filled" {
					open = append(open, string(st))
				}
			}
			if (tc.want == "") != (len(open) == 0) {
				t.Fatalf("%s: open states %v, want present=%v", tc.subject, open, tc.want == "")
			}
		})
	}
}

// covers: A2
func TestCatchupDispatchesEveryGapDay(t *testing.T) {
	t.Parallel()
	days := []string{"2026-12-01", "2026-12-02", "2026-12-03"}
	send, left := CatchupPlan(days, func(string) bool { return true }, 40)
	if !slices.Equal(send, days) || left != 0 {
		t.Fatalf("send %v left %d, want every day oldest first and none left", send, left)
	}
	send, left = CatchupPlan(days, func(d string) bool { return d != "2026-12-02" }, 40)
	if !slices.Equal(send, []string{"2026-12-01", "2026-12-03"}) || left != 1 {
		t.Fatalf("a day waiting out its backoff: send %v left %d", send, left)
	}
	send, left = CatchupPlan(days, func(string) bool { return true }, 2)
	if !slices.Equal(send, days[:2]) || left != 1 {
		t.Fatalf("budget of 2: send %v left %d, want the two oldest and one left for the next turn", send, left)
	}
}

// covers: A6
func TestCatchupLogsCounts(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	log := slog.New(slog.NewTextHandler(&out, nil))
	LogCatchup(log, "obs.price_bar", 3, 2, 1)
	LogCatchup(log, "obs.fx_rate", 0, 0, 0)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines %q, want one per call", lines)
	}
	for i, want := range [][]string{
		{"level=INFO", "dataset=obs.price_bar", "missing_days=3", "dispatched=2", "left=1"},
		{"level=INFO", "dataset=obs.fx_rate", "missing_days=0", "dispatched=0", "left=0"},
	} {
		for _, w := range want {
			if !strings.Contains(lines[i], w) {
				t.Errorf("line %q lacks %s", lines[i], w)
			}
		}
	}
}
