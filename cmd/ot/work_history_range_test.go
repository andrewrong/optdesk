package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioneod"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/workitem"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

const hrDataset = "obs.option_eod_jp"

// hrCalendar is the calendar of the world, XNYS closed on 12-25 and XTKS open, but for the day XTKS is closed.
type hrCalendar struct {
	adTokyo
	tokyoClosed contracts.Day
}

func (c hrCalendar) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	if id == "XTKS" && day == c.tokyoClosed {
		return clock.Session{CalendarID: id, Day: day}, nil
	}
	return c.adTokyo.Session(ctx, id, day)
}

// hrPage reads the calendar of the world and the items of its ledger for the page.
type hrPage struct {
	runview.Reader // the page reads the runs of a day of it only

	cal   clock.Calendar
	items *wlItems
}

func (p hrPage) Cells(context.Context, contracts.Day, contracts.Day) ([]coverage.Cell, error) {
	return nil, nil
}

func (hrPage) NewestObservations(context.Context) ([]coverage.Newest, error) { return nil, nil }

func (hrPage) Close() error { return nil }

func (hrPage) RunsOn(context.Context, contracts.Day) ([]runview.Row, error) { return nil, nil }

func (p hrPage) Sessions(ctx context.Context, calendar string, from, to contracts.Day) ([]coverage.Session, error) {
	var out []coverage.Session
	for d := from; d <= to; d = addDays(d, 1) {
		s, err := p.cal.Session(ctx, calendar, d)
		if err != nil {
			return nil, err
		}
		out = append(out, coverage.Session{Calendar: calendar, Day: d, IsSession: s.IsSession})
	}
	return out, nil
}

func (p hrPage) Unfinished(context.Context, contracts.Day) ([]workitemapi.Item, error) {
	p.items.mu.Lock()
	defer p.items.mu.Unlock()
	var out []workitemapi.Item
	for k, it := range p.items.items {
		if it.State != workitem.StateDone {
			out = append(out, workitemapi.Item{DatasetID: k.DatasetID, SubjectKey: k.SubjectKey, Day: k.Day,
				State: it.State, SourceReply: it.SourceReply})
		}
	}
	return out, nil
}

func (p hrPage) Recorded(context.Context, contracts.Day) ([]workitemapi.Key, error) {
	p.items.mu.Lock()
	defer p.items.mu.Unlock()
	var out []workitemapi.Key
	for k := range p.items.items {
		out = append(out, k)
	}
	return out, nil
}

// newHR is the option_eod_jp job over one stock, with a complete run of every key stored on each of days.
func newHR(t *testing.T, cal hrCalendar, days ...contracts.Day) (*adWorld, *eodBroker) {
	t.Helper()
	w := newAD(hsNow)
	w.cal = cal
	b := &eodBroker{now: w.clk.Now, asked: map[int64]int{}}
	for _, day := range days {
		for _, subject := range []string{"N225", "7203"} {
			run := store.Run{ID: string(day) + subject, Day: day,
				Key: contracts.ExpectedKey{DatasetID: hrDataset, SubjectKey: subject}, Status: store.RunDone,
				ReturnedN: 20, UsableN: 20}
			if err := w.ledger.RecordRun(context.Background(), run); err != nil {
				t.Fatal(err)
			}
		}
	}
	w.make = func(t *testing.T) []contracts.Job {
		t.Helper()
		a, _ := testApp(t, "")
		a.deps.newOptionEodJPWatch = optioneod.NewJPWithWatch
		f := jobFactory{d: a.deps, inst: storedInst{}, eod: storedEodWriter{}, clk: w.clk}.withList(listRowsOf(
			jobs.WatchEntry{Issuer: "edinet:E02144", Market: "JP",
				Contract: broker.Contract{SecType: "STK", Symbol: "7203", ConID: 1}})...)
		f.compute.OptionEod = hsRows{}
		j, err := f.optionEodJP(b)
		if err != nil {
			t.Fatal(err)
		}
		return []contracts.Job{j}
	}
	return w, b
}

// hrBuild is the options category of the page over the ledger of the world, with the option_eod_jp job alone.
func hrBuild(t *testing.T, w *adWorld) data_health_page.CategoryVM {
	t.Helper()
	read := hrPage{cal: w.cal, items: w.items}
	all := dataHealthJobs()
	only := slices.DeleteFunc(all, func(j data_health_page.Job) bool { return j.ID != "option_eod_jp" })
	day, err := dayOrDefault(fwClock{w.clk}, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := data_health_page.CompletionOf(t.Context(), data_health_page.Input{Now: w.clk.Now().UTC(), Today: day,
		Cov: read, Work: read, Jobs: only, OptionOpen: read, Zone: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range got.Block.Categories {
		if c.Key == "options" {
			return c
		}
	}
	t.Fatalf("no options category: %+v", got.Block)
	return data_health_page.CategoryVM{}
}

func hrLevel(c data_health_page.CategoryVM, day contracts.Day) string {
	for _, d := range c.Days {
		if d.Day == day {
			return d.Level
		}
	}
	return ""
}

// covers: A2
func TestOptionHistoryRecordedByRealShareOnEverySessionThePageShows(t *testing.T) {
	t.Parallel()
	t.Run("Tokyo trades on a New York holiday", func(t *testing.T) {
		t.Parallel()
		// The page starts at 12-11, the tenth session of New York; Tokyo has eleven from there, 12-25 among them.
		w, b := newHR(t, hrCalendar{adTokyo: adTokyo{wlHolidays{holiday: adHoliday}}}, "2026-12-11")

		w.boot(t)

		for _, subject := range []string{"N225", "7203"} {
			if got := w.item(hrDataset, subject, "2026-12-11"); got.State != workitem.StateDone {
				t.Errorf("%s 12-11 is %q %q, want done", subject, got.State, got.SourceReply)
			}
			if got := w.item(hrDataset, subject, "2026-12-25"); got.State != workitem.StateGivenUp {
				t.Errorf("%s 12-25 is %q, want given up", subject, got.State)
			}
			if got := w.item(hrDataset, subject, "2026-12-10"); got.State != "" {
				t.Errorf("%s 12-10 is before the page, recorded %q", subject, got.State)
			}
		}
		c := hrBuild(t, w)
		if got := hrLevel(c, "2026-12-11"); got != data_health_page.LevelOK {
			t.Errorf("12-11 is %q on the page: %+v", got, c.Open)
		}
		if n := len(b.times()); n != 0 {
			t.Errorf("%d contracts asked", n)
		}
	})
	t.Run("Tokyo is closed while New York trades", func(t *testing.T) {
		t.Parallel()
		w, _ := newHR(t, hrCalendar{adTokyo: adTokyo{wlHolidays{holiday: adHoliday}}, tokyoClosed: "2026-12-23"},
			"2026-12-22")

		w.boot(t)

		for _, subject := range []string{"N225", "7203"} {
			if got := w.item(hrDataset, subject, "2026-12-23"); got.State != "" {
				t.Errorf("%s has an item %q on a day without a session", subject, got.State)
			}
		}
		c := hrBuild(t, w)
		if got := hrLevel(c, "2026-12-23"); got != data_health_page.LevelOK {
			t.Errorf("12-23 is %q on the page: %+v", got, c.Open)
		}
		if i := slices.IndexFunc(c.Open, func(it data_health_page.OpenItem) bool { return it.Day == "2026-12-23" }); i >= 0 {
			t.Errorf("12-23 is listed: %+v", c.Open[i])
		}
	})
}
