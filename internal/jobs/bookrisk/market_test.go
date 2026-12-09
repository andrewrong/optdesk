package bookrisk

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/mark"
)

var (
	usMarket = shared.Market{ID: "book_risk", Calendar: "XNYS", Zone: "America/New_York", Offset: 45 * time.Minute,
		Calendars: []string{"XNYS", "XTKS"}, After: []string{"option_candidates", "position_marks"}, Rest: true}
	jpMarket = shared.Market{ID: "book_risk_jp", Calendar: "XTKS", Zone: "Asia/Tokyo", Offset: 45 * time.Minute,
		Calendars: []string{"XNYS", "XTKS"}, After: []string{"option_candidates_jp", "position_marks_jp"}}
)

// holidays are the days a calendar has no session although it is a weekday: the US Thanksgiving of 2026 and the
// Japanese Labor Thanksgiving Day.
var holidays = map[string]string{"XNYS": "2026-11-26", "XTKS": "2026-11-23"}

// calendarSessions answers the session days of each of the two calendars.
type calendarSessions struct{}

func (calendarSessions) SessionDays(_ context.Context, cal string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	f, _ := time.Parse(dayLayout, string(from))
	e, _ := time.Parse(dayLayout, string(to))
	var out []contracts.SessionDay
	for d := f; !d.After(e); d = d.AddDate(0, 0, 1) {
		weekday := d.Weekday() != time.Saturday && d.Weekday() != time.Sunday
		out = append(out, contracts.SessionDay{CalendarID: cal, SessionDay: types.SerializableDate{Time: d},
			IsSession: weekday && d.Format(dayLayout) != holidays[cal]})
	}
	return out, nil
}

// newestCapture holds the same capture whatever day is asked.
type newestCapture struct{ accountFake }

func (a newestCapture) Positions(_ context.Context, alias, _ string) ([]store.Position, error) {
	return a.w.capture[alias], nil
}

// closesByDay answers the marks of a session day: the stored close of each name of that day.
type closesByDay map[string][]mark.PositionMark

func (m closesByDay) Marks(_ context.Context, _, day string) ([]mark.PositionMark, error) {
	return m[day], nil
}

func closeMark(conID int64, day, price string) mark.PositionMark {
	return mark.PositionMark{ConID: conID, Price: price, Status: "ok", Basis: "mid", SessionDay: day}
}

// twoMarketBook is a book of a put and two shares: US share 5 and Tokyo share 6.
func twoMarketBook() *world {
	w := newWorld()
	w.addPut("mine", "AAA", "USD")
	w.capture["mine"] = append(w.capture["mine"],
		store.Position{Symbol: "UUU", SecType: "STOCK", Currency: "USD", ConID: 5, Quantity: "10"},
		store.Position{Symbol: "7203", SecType: "STOCK", Currency: "JPY", ConID: 6, Quantity: "100"})
	return w
}

func marketRun(t *testing.T, w *world, m shared.Market, day contracts.Day, marks closesByDay) contracts.Job {
	t.Helper()
	st := w.stores()
	st.SessionDays, st.Marks, st.Account = calendarSessions{}, marks, newestCapture{accountFake{w}}
	j, err := New(st, fixedClock{time.Date(2026, 11, 26, 21, 45, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if j, err = WithMarket(j, m); err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), day, nil); res.Err != nil {
		t.Fatalf("%s run: %v", m.ID, res.Err)
	}
	return j
}

// covers: A2
func TestBookRiskAfterEachMarketClose(t *testing.T) {
	t.Parallel()
	marks := closesByDay{
		"2026-11-20": {closeMark(5, "2026-11-20", "19"), closeMark(6, "2026-11-20", "2800")},
		"2026-11-23": {closeMark(5, "2026-11-23", "19.5")},
		"2026-11-25": {closeMark(5, "2026-11-25", "20"), closeMark(6, "2026-11-25", "2900")},
		"2026-11-26": {closeMark(6, "2026-11-26", "3000")},
	}
	t.Run("US holiday: the Tokyo close prices the Tokyo share, the US share keeps its last close", func(t *testing.T) {
		t.Parallel()
		w := twoMarketBook()
		j := marketRun(t, w, jpMarket, "2026-11-26", marks)
		if got := shareSpot(w.books["mine"], "7203"); got != "3000" {
			t.Errorf("Tokyo share priced at %q, want 3000 (the close of 2026-11-26)", got)
		}
		if got := shareSpot(w.books["mine"], "UUU"); got != "20" {
			t.Errorf("US share priced at %q, want 20 (its last close, 2026-11-25)", got)
		}
		if j.ID() != "book_risk_jp" {
			t.Errorf("id %q", j.ID())
		}
		if rows := w.lastInsert(); len(rows) == 0 {
			t.Error("the Tokyo instance wrote no book_risk row")
		}
	})
	t.Run("Tokyo holiday: the US close prices the US share, the Tokyo share keeps its last close", func(t *testing.T) {
		t.Parallel()
		w := twoMarketBook()
		marketRun(t, w, usMarket, "2026-11-23", marks)
		if got := shareSpot(w.books["mine"], "UUU"); got != "19.5" {
			t.Errorf("US share priced at %q, want 19.5", got)
		}
		if got := shareSpot(w.books["mine"], "7203"); got != "2800" {
			t.Errorf("Tokyo share priced at %q, want 2800 (its last close, 2026-11-20)", got)
		}
	})
}

// covers: A2
func TestBookRiskInstanceScheduleAndAfter(t *testing.T) {
	t.Parallel()
	w := newWorld()
	j, err := New(w.stores(), fixedClock{time.Date(2026, 11, 26, 21, 45, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if j, err = WithMarket(j, jpMarket); err != nil {
		t.Fatal(err)
	}
	s := j.(interface {
		Schedule() (string, string, string, time.Duration)
		After() []string
	})
	if cal, _, _, off := s.Schedule(); cal != "XTKS" || off != 45*time.Minute {
		t.Errorf("schedule %s %v, want XTKS 45m", cal, off)
	}
	if got := s.After(); !slices.Equal(got, jpMarket.After) {
		t.Errorf("After() = %v, want %v", got, jpMarket.After)
	}
	keys, hash, _ := j.Plan(context.Background(), "2026-11-26")
	_, other, _ := mustUS(t, w).Plan(context.Background(), "2026-11-26")
	if len(keys) != 1 || hash == other {
		t.Errorf("plan keys %v, hash equals the US instance's: %v", keys, hash == other)
	}
}

func mustUS(t *testing.T, w *world) contracts.Job {
	t.Helper()
	j, err := New(w.stores(), fixedClock{time.Date(2026, 11, 26, 21, 45, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if j, err = WithMarket(j, usMarket); err != nil {
		t.Fatal(err)
	}
	return j
}
