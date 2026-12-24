package option_candidates_page

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/optiontier"
	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

var (
	quoteZone = time.FixedZone("+08", 8*3600)
	// quoteComputed is when the candidates of the scenario were computed: 12-24 23:12 in the page zone.
	quoteComputed = time.Date(2026, 12, 24, 23, 12, 0, 0, quoteZone)
)

const quoteDay = contracts.Day("2026-12-24")

// quoteCalendar trades every weekday but Christmas Day, opening at 09:30 New York (14:30 UTC in December).
type quoteCalendar struct{}

func (quoteCalendar) Session(_ context.Context, _ string, day contracts.Day) (Session, error) {
	d, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return Session{}, err
	}
	ok := d.Weekday() != time.Saturday && d.Weekday() != time.Sunday && day != "2026-12-25"
	return Session{IsSession: ok, OpenAt: d.Add(14*time.Hour + 30*time.Minute)}, nil
}

// openSample are the real obs.option_open rows of underlying 163 (testdata, tab separated).
func openSample(t *testing.T) []contracts.OptionOpen {
	t.Helper()
	b, err := os.ReadFile("testdata/option_open_1224.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out []contracts.OptionOpen
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n")[1:] {
		f := strings.Split(line, "\t")
		id, err1 := strconv.Atoi(f[2])
		status, err2 := strconv.Atoi(f[4])
		at, err3 := time.Parse("2006-01-02 15:04:05.999999-07", f[5])
		if err1 != nil || err2 != nil || err3 != nil {
			t.Fatalf("bad sample line %q: %v %v %v", line, err1, err2, err3)
		}
		out = append(out, contracts.OptionOpen{InstrumentID: id, Status: status, ReceivedAt: at.UTC()})
	}
	return out
}

// quoteCompany is one company of the scenario: its underlying, contracts and whether its rows fell back to the close.
type quoteCompany struct {
	id          int
	instruments []int
	eod         bool
	computed    time.Time
}

// amdCompany holds the six contracts of the sample.
func amdCompany() quoteCompany {
	return quoteCompany{id: 163, instruments: []int{64379, 64380, 64381, 64382, 64383, 64384}, computed: quoteComputed}
}

// quoteConfig is the page of the companies with the stored open rows open.
func quoteConfig(open []contracts.OptionOpen, companies ...quoteCompany) Config {
	var rows []store.Candidate
	for _, co := range companies {
		for _, inst := range co.instruments {
			r := blockPut(inst, co.id, "85.00", "96.50", new("90.00"))
			r.ComputedAt = co.computed
			if co.eod {
				r.Marks = `["eod_fallback"]`
			}
			rows = append(rows, r)
		}
	}
	var vs []optiontierapi.Verdict
	for i := range rows {
		vs = append(vs, fitsVerdict(keyOf(rows, i)))
	}
	res := resultOf(vs...)
	names := map[int]string{}
	at := 0
	for _, co := range companies {
		key, n := strconv.Itoa(co.id), len(co.instruments)
		var keys []string
		for range n {
			keys = append(keys, keyOf(rows, at))
			at++
		}
		res.Companies = append(res.Companies, optiontierapi.CompanyCount{Company: key, Fits: n})
		res.Blocks = append(res.Blocks, optiontierapi.CompanyBlock{Company: key, State: optiontierapi.StateSellable, Shown: keys, InRange: keys})
		names[co.id] = "T" + key
	}
	c := tierConfig(rows, blockTierer{res: res})
	c.Candidates = fakeReader{rows: map[string][]store.Candidate{string(quoteDay) + "/short_put": rows}}
	c.Names = &namesFake{names: names}
	c.Zone, c.Calendar, c.OpenRows = quoteZone, quoteCalendar{}, &fakeOpen{rows: open}
	c.CurrentPrice = func(context.Context, string) (shared.CurrentPrice, bool, error) {
		return shared.CurrentPrice{Price: "96.50", At: quoteComputed}, true, nil
	}
	return c
}

type quoteLine struct {
	Key        string  `json:"key"`
	QuoteAt    *string `json:"quote_at"`
	QuoteShort string  `json:"quote_short"`
	QuoteText  string  `json:"quote_text"`
	QuoteEOD   *bool   `json:"quote_eod"`
}

type quoteDoc struct {
	Companies []quoteLine `json:"companies"`
	Texts     struct {
		QuoteSummary string `json:"quote_summary"`
	} `json:"texts"`
}

// quoteOf is the overview of the page built at 12-24 23:30 of the page zone.
func quoteOf(t *testing.T, c Config) (quoteDoc, map[string]quoteLine) {
	t.Helper()
	doc := overviewAt[quoteDoc](t, c, quoteDay, quoteComputed.Add(18*time.Minute))
	byKey := map[string]quoteLine{}
	for _, l := range doc.Companies {
		byKey[l.Key] = l
	}
	return doc, byKey
}

func checkQuote(t *testing.T, l quoteLine, at, short, text string, eod bool) {
	t.Helper()
	if deref(l.QuoteAt) != at || l.QuoteShort != short || l.QuoteText != text || l.QuoteEOD == nil || *l.QuoteEOD != eod {
		t.Errorf("%s = quote_at %q short %q text %q eod %v, want %q %q %q %v",
			l.Key, deref(l.QuoteAt), l.QuoteShort, l.QuoteText, l.QuoteEOD, at, short, text, eod)
	}
}

// recaptured is rows after a re-capture of the contract at at. As the real reader, it keeps one row an
// instrument, the latest.
func recaptured(rows []contracts.OptionOpen, id int, at time.Time) []contracts.OptionOpen {
	rows = slices.DeleteFunc(slices.Clone(rows), func(r contracts.OptionOpen) bool { return r.InstrumentID == id })
	return append(rows, contracts.OptionOpen{InstrumentID: id, Status: 1, ReceivedAt: at.UTC()})
}

// covers: A1
func TestQuoteTimeFromOpenScan(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		open            []contracts.OptionOpen
		at, short, text string
	}{
		"the latest scan of the company's contracts": {
			open: recaptured(openSample(t), 999, quoteComputed.Add(-time.Minute)), // another company's contract
			at:   "2026-12-24 22:52", short: "今日 22:52", text: "今日开盘扫描 22:52（纽约 09:52）",
		},
		"a manual re-capture before the computing counts, one after it does not": {
			open: recaptured(recaptured(openSample(t), 64379, quoteComputed.Add(-10*time.Minute)), 64380, quoteComputed.Add(5*time.Minute)),
			at:   "2026-12-24 23:02", short: "今日 23:02", text: "今日开盘扫描 23:02（纽约 10:02）",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, got := quoteOf(t, quoteConfig(tc.open, amdCompany()))
			checkQuote(t, got["163"], tc.at, tc.short, tc.text, false)
		})
	}
}

// covers: A1
func TestQuoteTimeFromOpenScanOnALaterDayNamesTheDate(t *testing.T) {
	t.Parallel()
	for name, at := range map[string]time.Time{
		"after midnight":                time.Date(2026, 12, 25, 0, 30, 0, 0, quoteZone),
		"saturday":                      time.Date(2026, 12, 26, 14, 0, 0, 0, quoteZone),
		"sunday":                        time.Date(2026, 12, 27, 14, 0, 0, 0, quoteZone),
		"the next session, before open": time.Date(2026, 12, 28, 14, 0, 0, 0, quoteZone),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := overviewAt[quoteDoc](t, quoteConfig(openSample(t), amdCompany()), quoteDay, at)
			checkQuote(t, doc.Companies[0], "2026-12-24 22:52", "12-24 22:52", "12-24 开盘扫描 22:52（纽约 09:52）", false)
		})
	}
}

// overviewAt is the US overview of the page Build sends for c on day at at.
func overviewAt[T any](t *testing.T, c Config, day contracts.Day, at time.Time) T {
	t.Helper()
	b, err := Build(context.Background(), c, nil, day, at)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Tiers *struct {
			Overview *T `json:"overview"`
		} `json:"short_put_tiers"`
	}
	if err := json.Unmarshal(b, &page); err != nil {
		t.Fatal(err)
	}
	if page.Tiers == nil || page.Tiers.Overview == nil {
		t.Fatal("no overview")
	}
	return *page.Tiers.Overview
}

// covers: A2
func TestQuoteTimeEodFallback(t *testing.T) {
	t.Parallel()
	co := amdCompany()
	co.eod = true
	// Stored open rows of the contracts change nothing: the rows were computed from the close.
	_, got := quoteOf(t, quoteConfig(openSample(t), co))
	checkQuote(t, got["163"], "", "昨收 12-23", "收盘价 12-23", true)

	t.Run("the previous trading day skips the weekend and the holiday", func(t *testing.T) {
		t.Parallel()
		c := quoteConfig(nil, co)
		rows := c.Candidates.(fakeReader).rows[string(quoteDay)+"/short_put"]
		c.Candidates = fakeReader{rows: map[string][]store.Candidate{"2026-12-28/short_put": rows}}
		doc := overviewAt[quoteDoc](t, c, "2026-12-28", time.Date(2026, 12, 28, 23, 30, 0, 0, quoteZone))
		checkQuote(t, doc.Companies[0], "", "昨收 12-24", "收盘价 12-24", true)
	})

	t.Run("one row from the close marks the company", func(t *testing.T) {
		t.Parallel()
		c := quoteConfig(openSample(t), amdCompany())
		c.Candidates.(fakeReader).rows[string(quoteDay)+"/short_put"][3].Marks = `["eod_fallback"]`
		_, got := quoteOf(t, c)
		checkQuote(t, got["163"], "", "昨收 12-23", "收盘价 12-23", true)
	})
}

type failingOpen struct{}

func (failingOpen) OptionOpen(context.Context, contracts.Day) ([]contracts.OptionOpen, error) {
	return nil, errors.New("boom")
}

// covers: A3
func TestQuoteTimeUnknownNotComputedAt(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(*Config){
		"no row of the company's contracts": func(c *Config) { c.OpenRows = &fakeOpen{} },
		"the rows cannot be read":           func(c *Config) { c.OpenRows = failingOpen{} },
		"no reader":                         func(c *Config) { c.OpenRows = nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := quoteConfig(nil, amdCompany())
			edit(&c)
			_, got := quoteOf(t, c)
			checkQuote(t, got["163"], "", "时间未知", "时间未知", false)
		})
	}
}

// A re-capture of the whole company replaces every row with one later than the computing: until the candidates
// are computed again, the time of the scan they used cannot be read.
func TestQuoteTimeUnknownNotComputedAtAfterFullRecapture(t *testing.T) {
	t.Parallel()
	open, co := openSample(t), amdCompany()
	for _, id := range co.instruments {
		open = recaptured(open, id, quoteComputed.Add(5*time.Minute))
	}
	_, got := quoteOf(t, quoteConfig(open, co))
	checkQuote(t, got["163"], "", "时间未知", "时间未知", false)
}

// covers: A5
func TestQuoteSummaryCounts(t *testing.T) {
	t.Parallel()
	earlier := quoteComputed.Add(-time.Hour)
	c := quoteConfig(openSample(t),
		amdCompany(),
		quoteCompany{id: 2407, instruments: []int{70001}, eod: true, computed: earlier},
		quoteCompany{id: 815, instruments: []int{70002}, eod: true, computed: earlier},
	)
	doc, _ := quoteOf(t, c)
	// The latest computing of the market's rows; the companies by source.
	want := "候选算于 12-24 23:12，用今日开盘扫描 1 家，用昨日收盘价 2 家"
	if doc.Texts.QuoteSummary != want {
		t.Errorf("quote_summary = %q, want %q", doc.Texts.QuoteSummary, want)
	}
}

// A company whose scan time cannot be read is counted apart, not among those using a scan.
// covers: A5
func TestQuoteSummaryCountsUnknownApart(t *testing.T) {
	t.Parallel()
	c := quoteConfig(openSample(t),
		amdCompany(),
		quoteCompany{id: 2407, instruments: []int{70001}, eod: true, computed: quoteComputed},
		quoteCompany{id: 815, instruments: []int{70002}, computed: quoteComputed}, // no open row
	)
	doc, _ := quoteOf(t, c)
	want := "候选算于 12-24 23:12，用今日开盘扫描 1 家，用昨日收盘价 1 家，时间未知 1 家"
	if doc.Texts.QuoteSummary != want {
		t.Errorf("quote_summary = %q, want %q", doc.Texts.QuoteSummary, want)
	}
}

// The summary says today and yesterday only where the companies' own rows bear it out.
// covers: A5
func TestQuoteSummaryCountsOnALaterDay(t *testing.T) {
	t.Parallel()
	eod := quoteCompany{id: 2407, instruments: []int{70001}, eod: true, computed: quoteComputed}
	for name, tc := range map[string]struct {
		at   time.Time
		want string
	}{
		"after midnight": {
			at:   time.Date(2026, 12, 25, 0, 30, 0, 0, quoteZone),
			want: "候选算于 12-24 23:12，用开盘扫描 1 家，用收盘价 1 家",
		},
		"sunday": {
			at:   time.Date(2026, 12, 27, 14, 0, 0, 0, quoteZone),
			want: "候选算于 12-24 23:12，用开盘扫描 1 家，用收盘价 1 家",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := overviewAt[quoteDoc](t, quoteConfig(openSample(t), amdCompany(), eod), quoteDay, tc.at)
			if doc.Texts.QuoteSummary != tc.want {
				t.Errorf("quote_summary = %q, want %q", doc.Texts.QuoteSummary, tc.want)
			}
		})
	}

	// On a Monday the scan is today's, but the close before it is Thursday's, not yesterday's.
	t.Run("the close before today's rows is not yesterday's", func(t *testing.T) {
		t.Parallel()
		monday := time.Date(2026, 12, 28, 23, 12, 0, 0, quoteZone)
		scanned, closed := amdCompany(), eod
		scanned.computed, closed.computed = monday, monday
		open := openSample(t)
		for _, id := range scanned.instruments {
			open = recaptured(open, id, monday.Add(-20*time.Minute))
		}
		c := quoteConfig(open, scanned, closed)
		rows := c.Candidates.(fakeReader).rows[string(quoteDay)+"/short_put"]
		c.Candidates = fakeReader{rows: map[string][]store.Candidate{"2026-12-28/short_put": rows}}
		doc := overviewAt[quoteDoc](t, c, "2026-12-28", monday.Add(18*time.Minute))
		want := "候选算于 12-28 23:12，用今日开盘扫描 1 家，用收盘价 1 家"
		if doc.Texts.QuoteSummary != want {
			t.Errorf("quote_summary = %q, want %q", doc.Texts.QuoteSummary, want)
		}
	})
}

// The yen summary names its market, so that the two can stand together at the head of the page.
func TestQuoteSummaryYen(t *testing.T) {
	t.Parallel()
	c, _ := jpConfig(t)
	c.Tiers = optiontier.New(&fakeEval{})
	b, err := Build(context.Background(), c, nil, usDay, jpNow)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"quote_summary":"日股候选算于 `) {
		t.Errorf("no yen quote_summary")
	}
}

// covers: A4
func TestScanProgressTimes(t *testing.T) {
	t.Parallel()
	utc := func(h, m int) time.Time { return time.Date(2026, 12, 24, h, m, 0, 0, time.UTC) }
	c := quoteConfig(nil, amdCompany())
	c.ScanProgress = func(context.Context) []ScanProgressRead {
		return []ScanProgressRead{
			{Market: "us", Planned: 4, Captured: 4, Usable: 4, First: utc(14, 35), Last: utc(15, 9)},
			{Market: "jp", Planned: 2, Captured: 2, Usable: 2, First: utc(0, 5), Last: utc(1, 0)},
			{Market: "us", Planned: 3}, // nothing stored yet
		}
	}
	b, err := Build(context.Background(), c, nil, quoteDay, quoteComputed)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Scan []struct {
			FirstAt  string `json:"first_at"`
			LastAt   string `json:"last_at"`
			TimeText string `json:"time_text"`
		} `json:"scan_progress"`
	}
	if err := json.Unmarshal(b, &page); err != nil {
		t.Fatal(err)
	}
	want := [][3]string{
		{"2026-12-24 22:35", "2026-12-24 23:09", "12-24 22:35–23:09（纽约 09:35–10:09）"},
		{"2026-12-24 08:05", "2026-12-24 09:00", "12-24 08:05–09:00（东京 09:05–10:00）"},
		{"", "", ""},
	}
	if len(page.Scan) != len(want) {
		t.Fatalf("scan_progress = %+v", page.Scan)
	}
	for i, w := range want {
		if got := [3]string{page.Scan[i].FirstAt, page.Scan[i].LastAt, page.Scan[i].TimeText}; got != w {
			t.Errorf("entry %d = %q, want %q", i, got, w)
		}
	}
}
