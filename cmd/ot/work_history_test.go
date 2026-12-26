package main

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioneod"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Expected is no plan: the ledger reads the stored plan of a past day.
func (fakeLedger) Expected(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return nil, "", nil
}

// hsNow is when the real samples were captured: Saturday 12-26.
var hsNow = time.Date(2026, 12, 26, 10, 11, 0, 0, time.UTC)

const hsDataset = "obs.option_eod"

// hsSample are the rows of option_eod in the captured file of received and usable contracts.
type hsSample struct {
	day              contracts.Day
	symbol           string
	returned, usable int
	errorCode        string
}

func hsSamples(t *testing.T) []hsSample {
	t.Helper()
	var out []hsSample
	for line := range strings.SplitSeq(strings.TrimRight(string(readTestdata(t, "option_received_1222_1224.txt")), "\n"), "\n") {
		f := strings.Split(line, "\t")
		if f[0] != hsDataset {
			continue
		}
		returned, err := strconv.Atoi(f[3])
		usable, err2 := strconv.Atoi(f[4])
		if err != nil || err2 != nil {
			t.Fatalf("counts of %q", line)
		}
		s := hsSample{day: contracts.Day(f[1]), symbol: f[2], returned: returned, usable: usable}
		if len(f) > 6 {
			s.errorCode = f[6]
		}
		out = append(out, s)
	}
	return out
}

// hsRows is the stored rows of option_eod, by underlying instrument id.
type hsRows map[int64][]contracts.OptionEod

func (r hsRows) OptionEod(_ context.Context, id int64, from, to contracts.Day) ([]contracts.OptionEod, error) {
	var out []contracts.OptionEod
	for _, row := range r[id] {
		if d := contracts.Day(row.SessionDay.Format(time.DateOnly)); d >= from && d <= to {
			out = append(out, row)
		}
	}
	return out, nil
}

// hsWorld is the option_eod job over the stocks of the sample: its stored rows and its run records.
type hsWorld struct {
	*adWorld
	broker *eodBroker
	rows   hsRows
}

func newHS(t *testing.T, now time.Time, samples []hsSample) *hsWorld {
	t.Helper()
	w := &hsWorld{adWorld: newAD(now), rows: hsRows{}}
	w.broker = &eodBroker{now: w.clk.Now, asked: map[int64]int{}}
	var entries []jobs.WatchEntry
	conIDs := map[string]int64{}
	for i, s := range samples {
		conID, seen := conIDs[s.symbol]
		if !seen {
			conID = int64(len(conIDs) + 1)
			conIDs[s.symbol] = conID
			entries = append(entries, jobs.WatchEntry{Market: "US", Contract: broker.Contract{Symbol: s.symbol,
				SecType: "STK", Exchange: "SMART", Currency: "USD", ConID: conID}})
		}
		// storedInst names the instrument of a con id conID+5000000.
		und := conID + 5000000
		day, _ := time.Parse(time.DateOnly, string(s.day))
		for k := range s.returned {
			price := 1.0
			row := contracts.OptionEod{SessionDay: types.SerializableDate{Time: day}, UnderlyingID: int(und),
				InstrumentID: int(und)*1000 + k, Status: 4, MarketDataType: 1}
			if k < s.usable {
				row.Status, row.Bid, row.Ask = 1, &price, &price
			}
			w.rows[und] = append(w.rows[und], row)
		}
		run := store.Run{ID: "r" + strconv.Itoa(i), Day: s.day,
			Key: contracts.ExpectedKey{DatasetID: hsDataset, SubjectKey: s.symbol}, Status: store.RunDone,
			ReturnedN: s.returned, UsableN: s.usable, ErrorCode: s.errorCode}
		if err := w.ledger.RecordRun(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}
	w.make = func(t *testing.T) []contracts.Job {
		t.Helper()
		a, _ := testApp(t, "")
		a.deps.newOptionEodWatch = optioneod.NewWithWatchSymbols
		f := jobFactory{d: a.deps, inst: storedInst{}, eod: storedEodWriter{}, clk: w.clk}.withList(listRowsOf(entries...)...)
		f.compute.OptionEod = w.rows
		j, err := f.optionEod(w.broker)
		if err != nil {
			t.Fatal(err)
		}
		return []contracts.Job{j}
	}
	return w
}

func (w *hsWorld) of(symbol string, day contracts.Day) workitem.Item {
	return w.item(hsDataset, symbol, day)
}

func (w *hsWorld) snapshot() map[workitem.Key]workitem.Item {
	w.items.mu.Lock()
	defer w.items.mu.Unlock()
	return maps.Clone(w.items.items)
}

// covers: A2
func TestOptionHistoryRecordedByRealShare(t *testing.T) {
	t.Parallel()
	t.Run("close pull by the captured counts", func(t *testing.T) {
		t.Parallel()
		samples := hsSamples(t)
		w := newHS(t, hsNow, samples)

		w.boot(t)

		for _, s := range samples {
			want := workitem.StateGivenUp
			if float64(s.usable) >= 0.95*float64(s.returned) {
				want = workitem.StateDone
			}
			got := w.of(s.symbol, s.day)
			if got.State != want {
				t.Errorf("%s %s (%d/%d) is %q, want %q", s.symbol, s.day, s.usable, s.returned, got.State, want)
			}
			if want == workitem.StateGivenUp {
				counts := "收到 " + strconv.Itoa(s.usable) + "/" + strconv.Itoa(s.returned)
				if !strings.Contains(got.SourceReply, counts) {
					t.Errorf("%s %s reply %q, want %q", s.symbol, s.day, got.SourceReply, counts)
				}
			}
		}
		if got := w.of("INTC", "2026-12-23"); got.State != workitem.StateGivenUp || !strings.Contains(got.SourceReply, "没有拉过") {
			t.Errorf("a day never pulled: %q %q, want given up, never pulled", got.State, got.SourceReply)
		}
	})
	t.Run("the first day of the ledger is judged by the share too", func(t *testing.T) {
		t.Parallel()
		// 22:00 UTC of 12-24, after the close: the day is the first the ledger sees.
		w := newHS(t, adEvening, []hsSample{{day: "2026-12-24", symbol: "INTC", returned: 118, usable: 4},
			{day: "2026-12-24", symbol: "NVDA", returned: 124, usable: 124}})

		w.boot(t)

		if got := w.of("INTC", "2026-12-24").State; got != workitem.StateGivenUp {
			t.Errorf("INTC with 4 of 118 is %q, want given up", got)
		}
		if got := w.of("NVDA", "2026-12-24").State; got != workitem.StateDone {
			t.Errorf("NVDA is %q, want done", got)
		}
	})
	t.Run("open pull by the stored rows", func(t *testing.T) {
		t.Parallel()
		w := newOP(opStock{"AAA", 20}, opStock{"BBB", 20})
		w.storeRows(20, w.ids["AAA"]...)
		w.storeRows(4, w.ids["BBB"]...)
		w.clk.Advance(hsNow.Sub(opOpen))

		w.boot(t)

		if got := w.stock("AAA").State; got != workitem.StateDone {
			t.Errorf("AAA is %q, want done", got)
		}
		if got := w.stock("BBB"); got.State != workitem.StateGivenUp || !strings.Contains(got.SourceReply, "收到 4/20") {
			t.Errorf("BBB is %q %q, want given up with 4 of 20", got.State, got.SourceReply)
		}
		if n := w.broker.calls(); n != 0 {
			t.Errorf("the broker was asked %d times", n)
		}
	})
}

// storeRows stores the rows of the pull of 12-24 for the first n of ids with a quote, the rest without a field.
func (w *opWorld) storeRows(n int, ids ...int) {
	day, _ := time.Parse(time.DateOnly, string(opDay))
	var rows []contracts.OptionOpen
	for i, id := range ids {
		r := contracts.OptionOpen{SessionDay: types.SerializableDate{Time: day}, Slot: "0945", InstrumentID: id,
			UnderlyingID: id / 1000, Status: 3}
		if i < n {
			price := 1.0
			r.Status, r.Bid, r.Ask = 1, &price, &price
		}
		rows = append(rows, r)
	}
	_ = w.stores.InsertOptionOpen(context.Background(), rows)
}

// covers: A3
func TestUnderShareDayShowsReceivedOfExpected(t *testing.T) {
	t.Parallel()
	w := newHS(t, hsNow, []hsSample{{day: "2026-12-22", symbol: "INTC", returned: 118, usable: 4}})

	w.boot(t)

	if got := w.of("INTC", "2026-12-22"); got.State != workitem.StateGivenUp || !strings.Contains(got.SourceReply, "收到 4/118") {
		t.Fatalf("INTC is %q with reply %q, want given up with 4 of 118", got.State, got.SourceReply)
	}
}

// covers: A4
func TestHistoryRecordingPullsAndAlertsNothing(t *testing.T) {
	t.Parallel()
	w := newHS(t, hsNow, hsSamples(t))

	w.boot(t)
	w.hours(t, 2)
	sender := &textSender{}
	guNotifier(w.items, &memSent{}, sender, nil).pass(t.Context())

	if got := w.of("INTC", "2026-12-22").State; got != workitem.StateGivenUp {
		t.Fatalf("nothing was recorded: INTC is %q", got)
	}
	if n := len(w.broker.times()); n != 0 {
		t.Errorf("%d contracts asked", n)
	}
	if len(sender.texts) != 0 {
		t.Errorf("messages sent: %q", sender.texts)
	}
}

// covers: A5
func TestHistoryRecordedOnlyOnce(t *testing.T) {
	t.Parallel()
	w := newHS(t, hsNow, hsSamples(t))

	w.boot(t)
	first := w.snapshot()
	w.boot(t)

	if got := w.of("INTC", "2026-12-22").State; got != workitem.StateGivenUp {
		t.Fatalf("nothing was recorded: INTC is %q", got)
	}
	if second := w.snapshot(); !maps.Equal(first, second) {
		t.Errorf("the restart changed the items: %d then %d", len(first), len(second))
	}
}

// covers: A6
func TestSessionMissedWhileDownIsRecorded(t *testing.T) {
	t.Parallel()
	w := newOP(opStock{"AAA", 20})
	w.clk.Advance(hsNow.Sub(opOpen)) // the scheduler was down the whole session of 12-24

	w.boot(t)

	if got := w.stock("AAA"); got.State != workitem.StateGivenUp || !strings.Contains(got.SourceReply, "没有拉过") {
		t.Errorf("AAA is %q %q, want given up, never pulled", got.State, got.SourceReply)
	}
}

// covers: A8
func TestHolidayGetsNoRecordedItems(t *testing.T) {
	t.Parallel()
	w := newHS(t, hsNow, hsSamples(t))

	w.boot(t)

	var days []contracts.Day
	for key := range w.snapshot() {
		if key.DatasetID == hsDataset {
			days = append(days, key.Day)
		}
	}
	slices.Sort(days)
	days = slices.Compact(days)
	// The ten sessions up to 12-24: no weekend, and 12-25 has none.
	want := []contracts.Day{"2026-12-11", "2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18",
		"2026-12-21", "2026-12-22", "2026-12-23", "2026-12-24"}
	if !slices.Equal(days, want) {
		t.Errorf("recorded days %v, want %v", days, want)
	}
}

// covers: A3
func TestUnderShareDayShowsReceivedOfExpectedForALivePull(t *testing.T) {
	t.Parallel()
	w := newOP(opStock{"AAA", 20})
	w.broker.set(opSilent, w.ids["AAA"][4:]...)

	w.boot(t)
	w.minutes(t, 90)

	if got := w.stock("AAA"); got.State != workitem.StateGivenUp || !strings.Contains(got.SourceReply, "收到 4/20") {
		t.Fatalf("AAA is %q with reply %q, want given up with 4 of 20", got.State, got.SourceReply)
	}
}
