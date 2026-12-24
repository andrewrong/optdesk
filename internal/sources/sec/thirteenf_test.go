package sec

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

// edgar is a fake of both SEC hosts over the recorded samples of testdata/thirteenf.
type edgar struct {
	src *thirteenF
	clk *clockwork.FakeClock

	mu       sync.Mutex
	paths    []string
	agents   []string
	accepts  []string
	at       []time.Time
	override map[string]string // path suffix to body; "" means not there
	status   int
}

func newEdgar(t *testing.T) *edgar {
	t.Helper()
	e := &edgar{clk: clockwork.NewFakeClock(), override: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(e.serve))
	t.Cleanup(srv.Close)
	src, err := NewThirteenF(sources.ThirteenFConfig{DataURL: srv.URL + "/data", ArchiveURL: srv.URL + "/www", UserAgent: secret, Clock: e.clk})
	if err != nil {
		t.Fatal(err)
	}
	e.src = src.(*thirteenF)
	// A paced wait moves the fake clock instead of real time.
	e.src.sleep = func(ctx context.Context, d time.Duration) error {
		e.clk.Advance(d)
		return ctx.Err()
	}
	return e
}

func (e *edgar) serve(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.paths = append(e.paths, r.URL.Path)
	e.agents = append(e.agents, r.Header.Get("User-Agent"))
	e.accepts = append(e.accepts, r.Header.Get("Accept"))
	e.at = append(e.at, e.clk.Now())
	if e.status != 0 {
		w.WriteHeader(e.status)
		_, _ = w.Write([]byte("response-body-marker"))
		return
	}
	for suffix, body := range e.override {
		if strings.HasSuffix(r.URL.Path, suffix) {
			if body == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(body))
			return
		}
	}
	file := ""
	if p, ok := strings.CutPrefix(r.URL.Path, "/www/Archives/edgar/data/"); ok {
		parts := strings.Split(p, "/")
		if len(parts) == 3 {
			file = filepath.Join(parts[0]+"-"+parts[1], parts[2])
		}
	}
	if name, ok := strings.CutPrefix(r.URL.Path, "/data/submissions/"); ok {
		file = "submissions-" + name
	}
	body, err := os.ReadFile(filepath.Join("testdata", "thirteenf", filepath.Clean("/"+file)))
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_, _ = w.Write(body)
}

func (e *edgar) fetch(t *testing.T, cik, accession string) sources.ThirteenFDocument {
	t.Helper()
	doc, err := e.src.FetchFiling(context.Background(), cik, accession)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func wantKind(t *testing.T, err error, kind contracts.ErrorKind) {
	t.Helper()
	var te contracts.TypedError
	if !errors.As(err, &te) || te.Kind() != kind {
		t.Fatalf("err %v, want kind %v", err, kind)
	}
	if strings.Contains(err.Error(), "response-body-marker") || strings.Contains(err.Error(), secret) {
		t.Errorf("error leaks: %v", err)
	}
}

// covers: A6
func TestThirteenFFetchPaced(t *testing.T) {
	t.Parallel()
	t.Run("index first, agent and spacing", func(t *testing.T) {
		t.Parallel()
		e := newEdgar(t)
		doc := e.fetch(t, "0001709323", "0002043585-26-000030")
		const dir = "/www/Archives/edgar/data/1709323/000204358526000030/"
		if want := []string{dir + "index.json", dir + "primary_doc.xml", dir + "13fhciq326.xml"}; !slices.Equal(e.paths, want) {
			t.Fatalf("paths %v", e.paths)
		}
		for i := range e.paths {
			if e.agents[i] != secret {
				t.Errorf("agent %d = %q", i, e.agents[i])
			}
			if i > 0 && e.at[i].Sub(e.at[i-1]) < 200*time.Millisecond {
				t.Errorf("request %d only %v after the previous", i, e.at[i].Sub(e.at[i-1]))
			}
			if strings.HasSuffix(e.paths[i], ".xml") && e.accepts[i] == "application/json" {
				t.Errorf("accept of %s is %q", e.paths[i], e.accepts[i])
			}
		}
		if !doc.FetchedAt.Equal(e.clk.Now()) {
			t.Errorf("fetched at %v", doc.FetchedAt)
		}
	})
	for _, c := range []struct {
		status int
		kind   contracts.ErrorKind
	}{{404, contracts.Permanent}, {429, contracts.Retryable}, {503, contracts.Retryable}} {
		t.Run(http.StatusText(c.status), func(t *testing.T) {
			t.Parallel()
			e := newEdgar(t)
			e.status = c.status
			_, err := e.src.FetchFiling(context.Background(), "1709323", "0002043585-26-000030")
			wantKind(t, err, c.kind)
		})
	}
}

type holding struct {
	cusip         string
	value, amount int64
}

// covers: A1
func TestThirteenFParseNamespaces(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, cik, accession string
		rows                 []holding
	}{
		{"ns1 prefix, Himalaya", "1709323", "0002043585-26-000030", []holding{
			{"02079K305", 875098664, 2543300}, {"02079K107", 835255962, 2451300}, {"037833100", 36832012, 110600},
			{"084670702", 551886948, 1108318}, {"227046109", 104064880, 887093}, {"27579R104", 344073179, 2776351},
			{"722304102", 916661615, 11761119}, {"88034P109", 117558000, 14824464},
		}},
		{"default namespace, Pershing 2026Q3", "2026053", "0001172661-26-005427", []holding{
			{"H01301128", 954175943, 14736308}, {"023135106", 2119214838, 8505779}, {"11271J107", 1871531870, 51331099},
			{"44267T102", 1387888952, 18852064}, {"44267T102", 662580000, 9000000}, {"45866F104", 1008855725, 6635899},
			{"57636Q104", 1041406426, 1888419}, {"30303M102", 2054651769, 2833299}, {"594918104", 2084825149, 4064779},
			{"64110L106", 1072418728, 15412744}, {"71531U102", 10309165762, 184289699}, {"71531T105", 148400000, 4000000},
			{"76131D103", 1564263175, 22007079}, {"78409V104", 1022921853, 2593155}, {"812215200", 114994324, 5023780},
			{"90353T100", 2347719794, 34268279}, {"92826C839", 1031535818, 2870720},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc := newEdgar(t).fetch(t, c.cik, c.accession)
			var got []holding
			for _, r := range doc.Rows {
				got = append(got, holding{r.CUSIP, r.ValueUSD, r.Amount})
				if r.AmountType != "SH" {
					t.Errorf("%s amount type %q", r.CUSIP, r.AmountType)
				}
			}
			if !slices.Equal(got, c.rows) {
				t.Errorf("rows %+v", got)
			}
		})
	}
	t.Run("every text and voting field", func(t *testing.T) {
		t.Parallel()
		r := newEdgar(t).fetch(t, "1336528", "0001172661-26-002336").Rows[0]
		if r.Issuer != "ALPHABET INC" || r.Class != "CAP STK CL A" || r.Discretion != "SOLE" ||
			r.VotingSole != 32376 || r.VotingShared != 0 || r.VotingNone != 0 {
			t.Errorf("row %+v", r)
		}
	})
	for name, body := range map[string]string{
		"not XML":       "<html>response-body-marker",
		"another root":  "<other/>",
		"value is text": "<informationTable><infoTable><cusip>1</cusip><value>response-body-marker</value></infoTable></informationTable>",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEdgar(t)
			e.override["13fhciq326.xml"] = body
			_, err := e.src.FetchFiling(context.Background(), "1709323", "0002043585-26-000030")
			wantKind(t, err, contracts.Permanent)
		})
	}
}

// covers: A2
func TestThirteenFPrimaryDocAmendment(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, cik, accession string
		want                 sources.ThirteenFCover
	}{
		{"new holdings", "2026053", "0001172661-26-005426", sources.ThirteenFCover{
			SubmissionType: "13F-HR/A", Period: "2026-06-30", IsAmendment: true, AmendmentNo: 1, AmendmentType: "NEW HOLDINGS",
			ReportType: "13F HOLDINGS REPORT", ManagerName: "PERSHING SQUARE INC.", TableEntryTotal: 1, TableValueTotal: 6055759509,
		}},
		{"restatement", "1001085", "0001193125-26-467250", sources.ThirteenFCover{
			SubmissionType: "13F-HR/A", Period: "2026-09-30", IsAmendment: true, AmendmentNo: 1, AmendmentType: "RESTATEMENT",
			ReportType: "13F HOLDINGS REPORT", ManagerName: "BROOKFIELD Corp /ON/", TableEntryTotal: 319, TableValueTotal: 81708237860,
		}},
		{"original", "1001085", "0001193125-26-464328", sources.ThirteenFCover{
			SubmissionType: "13F-HR", Period: "2026-09-30",
			ReportType: "13F COMBINATION REPORT", ManagerName: "BROOKFIELD Corp /ON/", TableEntryTotal: 319, TableValueTotal: 81399794511,
		}},
		{"original without isAmendment", "949509", "0000949509-26-000005", sources.ThirteenFCover{
			SubmissionType: "13F-HR", Period: "2026-06-30",
			ReportType: "13F COMBINATION REPORT", ManagerName: "OAKTREE CAPITAL MANAGEMENT LP", TableEntryTotal: 145, TableValueTotal: 7206070520,
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := newEdgar(t).fetch(t, c.cik, c.accession).Cover
			got.OtherManagers = nil
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("cover %+v", got)
			}
		})
	}
	t.Run("broken cover", func(t *testing.T) {
		t.Parallel()
		e := newEdgar(t)
		e.override[primaryDoc] = "<edgarSubmission>response-body-marker"
		_, err := e.src.FetchFiling(context.Background(), "1709323", "0002043585-26-000030")
		wantKind(t, err, contracts.Permanent)
	})
}

// covers: A3
func TestThirteenFOtherManagers(t *testing.T) {
	t.Parallel()
	t.Run("Brookfield list and row numbers", func(t *testing.T) {
		t.Parallel()
		doc := newEdgar(t).fetch(t, "1001085", "0001193125-26-464328")
		got := doc.Cover.OtherManagers
		if len(got) != 8 {
			t.Fatalf("managers %+v", got)
		}
		for i, m := range got {
			if m.Seq != i+1 {
				t.Errorf("manager %d has seq %d", i, m.Seq)
			}
		}
		for i, want := range map[int]sources.ThirteenFManager{
			6: {Seq: 7, Name: "Oaktree Capital Management, L.P.", FileNumber: "028-05050"},
			7: {Seq: 8, Name: "Oaktree Fund Advisors, LLC", FileNumber: "028-21340"},
		} {
			if got[i] != want {
				t.Errorf("manager %d = %+v", i, got[i])
			}
		}
		if !slices.Equal(doc.Rows[1].OtherManagers, []int{5}) || len(doc.Rows[0].OtherManagers) != 0 {
			t.Errorf("rows %v %v", doc.Rows[0].OtherManagers, doc.Rows[1].OtherManagers)
		}
	})
	t.Run("CIK kept", func(t *testing.T) {
		t.Parallel()
		got := newEdgar(t).fetch(t, "2026053", "0001172661-26-005426").Cover.OtherManagers
		want := sources.ThirteenFManager{Seq: 1, Name: "Pershing Square Capital Management, L.P.", CIK: "0001336528", FileNumber: "028-11694"}
		if len(got) != 6 || got[0] != want {
			t.Errorf("managers %+v", got)
		}
	})
	for _, c := range []struct {
		name, cik, accession string
		want                 []int
	}{
		{"comma and space", "2026053", "0001172661-26-003790", []int{1, 2, 3, 4}},
		{"comma", "949509", "0000949509-26-000005", []int{1, 2}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			rows := newEdgar(t).fetch(t, c.cik, c.accession).Rows
			if !slices.ContainsFunc(rows, func(r sources.ThirteenFRow) bool { return slices.Equal(r.OtherManagers, c.want) }) {
				t.Errorf("no row with managers %v", c.want)
			}
		})
	}
	t.Run("only a CIK or only a name", func(t *testing.T) {
		t.Parallel()
		e := newEdgar(t)
		e.override[primaryDoc] = `<edgarSubmission>
<headerData><submissionType>13F-HR</submissionType><filerInfo><periodOfReport>09-30-2026</periodOfReport></filerInfo></headerData>
<formData><summaryPage><otherManagers2Info>
<otherManager2><sequenceNumber>1</sequenceNumber><otherManager><cik>0000000001</cik></otherManager></otherManager2>
<otherManager2><sequenceNumber>2</sequenceNumber><otherManager><name>Only Name</name></otherManager></otherManager2>
</otherManagers2Info></summaryPage></formData></edgarSubmission>`
		got := e.fetch(t, "1709323", "0002043585-26-000030").Cover.OtherManagers
		if want := []sources.ThirteenFManager{{Seq: 1, CIK: "0000000001"}, {Seq: 2, Name: "Only Name"}}; !slices.Equal(got, want) {
			t.Errorf("managers %+v", got)
		}
	})
}

// covers: A4
func TestThirteenFParsePRNAndPutCall(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, cik, accession string
		withPutCall          int
	}{
		{"Brookfield original", "1001085", "0001193125-26-464328", 8},
		{"Oaktree 2026Q2", "949509", "0000949509-26-000005", 7},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var putCall, prn int
			for _, r := range newEdgar(t).fetch(t, c.cik, c.accession).Rows {
				if r.PutCall == "Put" || r.PutCall == "Call" {
					putCall++
				}
				if r.AmountType == "PRN" {
					prn++
				}
			}
			if putCall != c.withPutCall || prn == 0 {
				t.Errorf("putCall rows %d, PRN rows %d", putCall, prn)
			}
		})
	}
	t.Run("values as filed", func(t *testing.T) {
		t.Parallel()
		rows := newEdgar(t).fetch(t, "949509", "0000949509-26-000005").Rows
		first := rows[0]
		if first.CUSIP != "008073AA6" || first.AmountType != "PRN" || first.PutCall != "" || first.Amount != 11799000 {
			t.Errorf("first row %+v", first)
		}
		var got []string
		for _, r := range rows {
			if r.PutCall != "" {
				got = append(got, r.PutCall)
			}
		}
		if want := []string{"Call", "Call", "Put", "Put", "Call", "Put", "Put"}; !slices.Equal(got, want) {
			t.Errorf("putCall %v", got)
		}
	})
}

const noticeDoc = `<edgarSubmission>
<headerData><submissionType>13F-NT</submissionType><filerInfo><periodOfReport>09-30-2026</periodOfReport></filerInfo></headerData>
<formData><coverPage><isAmendment>false</isAmendment><filingManager><name>NOTICE MANAGER</name></filingManager>
<reportType>13F NOTICE</reportType></coverPage></formData></edgarSubmission>`

const noTableIndex = `{"directory":{"item":[{"name":"0002043585-26-000030-index.json"},{"name":"primary_doc.xml"}]}}`

// covers: A7
func TestThirteenFNoticeHasNoRows(t *testing.T) {
	t.Parallel()
	for name, override := range map[string]map[string]string{
		"notice":                   {"index.json": noTableIndex, primaryDoc: noticeDoc},
		"notice with another XML":  {primaryDoc: noticeDoc, "13fhciq326.xml": ""},
		"holdings without a table": {"index.json": noTableIndex},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEdgar(t)
			e.override = override
			doc := e.fetch(t, "1709323", "0002043585-26-000030")
			if len(doc.Rows) != 0 || doc.Cover.Period != "2026-09-30" || doc.Cover.ManagerName == "" || doc.FetchedAt.IsZero() {
				t.Errorf("doc %+v", doc)
			}
		})
	}
}

// olderPage is built by hand (no recorded page): a page of filings.files is the columnar object of
// filings.recent without a wrapper.
const olderPage = `{"accessionNumber":["0000950123-17-000002","0000950123-17-000001","0000950123-16-000009","0000950123-16-000008"],
"filingDate":["2017-02-14","2017-02-10","2016-12-01","2016-11-14"],
"reportDate":["2016-12-31","","2016-09-30","2016-09-30"],
"acceptanceDateTime":["2017-02-14T21:00:00.000Z","2017-02-10T21:00:00.000Z","2016-12-01T21:00:00.000Z","2016-11-14T21:00:00.000Z"],
"form":["13F-NT/A","10-K","13F-NT","13F-HR/A"]}`

// covers: A5
func TestThirteenFListFilings(t *testing.T) {
	t.Parallel()
	const page = "CIK0001067983-submissions-001.json"
	t.Run("recent and older pages", func(t *testing.T) {
		t.Parallel()
		e := newEdgar(t)
		e.override[page] = olderPage
		got, err := e.src.ListFilings(context.Background(), "1067983")
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"/data/submissions/CIK0001067983.json", "/data/submissions/" + page}; !slices.Equal(e.paths, want) {
			t.Errorf("paths %v", e.paths)
		}
		// 14 13F rows of the sample and 3 of the older page; forms 3, 4, 13D and 10-K are dropped.
		if len(got) != 17 {
			t.Fatalf("%d filings: %+v", len(got), got)
		}
		first := sources.ThirteenFFiling{Accession: "0000950123-16-000008", Form: "13F-HR/A", Period: "2016-09-30",
			FilingDate: "2016-11-14", AcceptedAt: time.Date(2016, 11, 14, 21, 0, 0, 0, time.UTC)}
		last := sources.ThirteenFFiling{Accession: "0001193125-26-463399", Form: "13F-HR", Period: "2026-09-30",
			FilingDate: "2026-11-16", AcceptedAt: time.Date(2026, 11, 16, 21, 0, 4, 0, time.UTC)}
		if got[0] != first || got[16] != last {
			t.Errorf("first %+v last %+v", got[0], got[16])
		}
		if !slices.IsSortedFunc(got, func(a, b sources.ThirteenFFiling) int {
			return strings.Compare(string(a.FilingDate), string(b.FilingDate))
		}) {
			t.Errorf("not by filing day: %+v", got)
		}
		forms := map[string]int{}
		for _, f := range got {
			forms[f.Form]++
		}
		if want := map[string]int{"13F-HR": 11, "13F-HR/A": 4, "13F-NT": 1, "13F-NT/A": 1}; !maps.Equal(forms, want) {
			t.Errorf("forms %v", forms)
		}
	})
	for name, body := range map[string]string{
		"not JSON":      "response-body-marker",
		"short columns": `{"accessionNumber":["0000950123-16-000008"],"form":["13F-HR"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEdgar(t)
			e.override[page] = body
			_, err := e.src.ListFilings(context.Background(), "1067983")
			wantKind(t, err, contracts.Permanent)
		})
	}
	t.Run("unknown CIK", func(t *testing.T) {
		t.Parallel()
		_, err := newEdgar(t).src.ListFilings(context.Background(), "1")
		wantKind(t, err, contracts.Permanent)
	})
}

func TestThirteenFRemainingSamples(t *testing.T) {
	t.Parallel()
	t.Run("Berkshire keeps a split CUSIP apart", func(t *testing.T) {
		t.Parallel()
		rows := newEdgar(t).fetch(t, "1067983", "0001193125-26-463399").Rows
		var split []int64
		for _, r := range rows {
			if r.CUSIP == "025816109" {
				split = append(split, r.ValueUSD)
			}
		}
		if len(rows) != 16 || !slices.Equal(split, []int64{349697362, 45329463785, 425652723}) {
			t.Errorf("%d rows, split %v", len(rows), split)
		}
	})
	t.Run("Oaktree ns1 restatement", func(t *testing.T) {
		t.Parallel()
		doc := newEdgar(t).fetch(t, "949509", "0000949509-26-000004")
		var prn, putCall int
		for _, r := range doc.Rows {
			if r.AmountType == "PRN" {
				prn++
			}
			if r.PutCall != "" {
				putCall++
			}
		}
		if doc.Cover.AmendmentType != "RESTATEMENT" || len(doc.Rows) != 14 || prn != 6 || putCall != 5 {
			t.Errorf("%q: %d rows, %d PRN, %d putCall", doc.Cover.AmendmentType, len(doc.Rows), prn, putCall)
		}
	})
}

// Form 13F values filed before 2023-01-03 are in thousands of dollars. The filing documents are built by
// hand (no recorded sample is that old).
// covers: A1
func TestThirteenFValueUnit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, accession, modified, period string
		want                              int64
	}{
		{"filed 2013", "0000950123-13-000001", "2013-08-14 10:00:00", "06-30-2013", 5000},
		{"filed 2022", "0000950123-22-000001", "2022-11-14 16:00:00", "09-30-2022", 5000},
		{"filed 2023 for an old period", "0000950123-23-000001", "2023-01-03 09:00:00", "09-30-2022", 5},
		{"accepted late on 2022-12-30, filed 2023-01-03", "0000950123-22-000002", "2022-12-30 17:45:00", "09-30-2022", 5},
		{"accepted early on 2022-12-30", "0000950123-22-000003", "2022-12-30 17:00:00", "09-30-2022", 5000},
		{"filed 2022, folder rewritten later", "0000950123-22-000004", "2024-06-01 09:00:00", "09-30-2022", 5000},
		{"filed 1999", "0000950123-99-000001", "2001-01-01 09:00:00", "09-30-1999", 5000},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEdgar(t)
			e.override = map[string]string{
				"index.json": `{"directory":{"item":[{"last-modified":"` + c.modified + `","name":"primary_doc.xml"},` +
					`{"last-modified":"` + c.modified + `","name":"table.xml"}]}}`,
				primaryDoc: `<edgarSubmission><headerData><submissionType>13F-HR</submissionType><filerInfo><periodOfReport>` +
					c.period + `</periodOfReport></filerInfo></headerData><formData><summaryPage>` +
					`<tableValueTotal>5</tableValueTotal></summaryPage></formData></edgarSubmission>`,
				"table.xml": `<informationTable><infoTable><cusip>037833100</cusip><value>5</value>` +
					`<shrsOrPrnAmt><sshPrnamt>7</sshPrnamt><sshPrnamtType>SH</sshPrnamtType></shrsOrPrnAmt>` +
					`<votingAuthority><Sole>7</Sole><Shared>0</Shared><None>0</None></votingAuthority></infoTable></informationTable>`,
			}
			doc := e.fetch(t, "1067983", c.accession)
			if doc.Cover.TableValueTotal != c.want || doc.Rows[0].ValueUSD != c.want || doc.Rows[0].Amount != 7 {
				t.Errorf("total %d, value %d, amount %d", doc.Cover.TableValueTotal, doc.Rows[0].ValueUSD, doc.Rows[0].Amount)
			}
		})
	}
}

// fetchRows fetches a filing whose information table is built by hand from the given rows (SEC gave no
// sample of the two filings that failed).
func fetchRows(t *testing.T, rows ...string) (sources.ThirteenFDocument, error) {
	t.Helper()
	e := newEdgar(t)
	e.override["13fhciq326.xml"] = "<informationTable>" + strings.Join(rows, "") + "</informationTable>"
	return e.src.FetchFiling(context.Background(), "1709323", "0002043585-26-000030")
}

func infoTable(value, amount, otherManager string) string {
	return `<infoTable><cusip>037833100</cusip><value>` + value + `</value><shrsOrPrnAmt><sshPrnamt>` + amount +
		`</sshPrnamt><sshPrnamtType>SH</sshPrnamtType></shrsOrPrnAmt><otherManager>` + otherManager +
		`</otherManager><votingAuthority><Sole>7</Sole><Shared>0</Shared><None>0</None></votingAuthority></infoTable>`
}

// covers: A1
func TestThirteenFOtherManagerSeparators(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, text string
		want       []int
	}{
		{"comma", "1,2,3", []int{1, 2, 3}},
		{"semicolon", "1;2;3", []int{1, 2, 3}},
		{"space", "1 2 3", []int{1, 2, 3}},
		{"mixed with empty parts", " 4, 5;;6\n7 ,", []int{4, 5, 6, 7}},
		{"only separators", " ; , ", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc, err := fetchRows(t, infoTable("5", "7", c.text))
			if err != nil {
				t.Fatal(err)
			}
			if got := doc.Rows[0].OtherManagers; !slices.Equal(got, c.want) {
				t.Errorf("managers %v, want %v", got, c.want)
			}
		})
	}
}

// covers: A2
func TestThirteenFOtherManagerTextKeepsRow(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("长", 50)
	for _, c := range []struct {
		name     string
		texts    []string
		managers []int // of the first row
		note     string
	}{
		{"word", []string{"NONE"}, nil, `otherManager: dropped "NONE" in 1 rows`},
		{"numbers kept", []string{"1, N/A; 2 0 -3"}, []int{1, 2}, `otherManager: dropped "N/A 0 -3" in 1 rows`},
		{"rows counted, a text once", []string{"NONE", "1", "NONE", "N/A"}, nil,
			`otherManager: dropped "NONE, N/A" in 3 rows`},
		{"cut to 40 characters", []string{long}, nil, `otherManager: dropped "` + strings.Repeat("长", 40) + `" in 1 rows`},
		{"number above int32", []string{"2147483647, 2147483648 010203040506"}, []int{2147483647},
			`otherManager: dropped "2147483648 010203040506" in 1 rows`},
		{"nothing dropped", []string{"1,2"}, []int{1, 2}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var rows []string
			for _, text := range c.texts {
				rows = append(rows, infoTable("5", "7", text))
			}
			doc, err := fetchRows(t, rows...)
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.Rows) != len(c.texts) || doc.Rows[0].Amount != 7 || !slices.Equal(doc.Rows[0].OtherManagers, c.managers) {
				t.Errorf("rows %+v", doc.Rows)
			}
			if doc.Note != c.note {
				t.Errorf("note %q, want %q", doc.Note, c.note)
			}
		})
	}
}

func TestThirteenFRequiredNumbersStillFail(t *testing.T) {
	t.Parallel()
	for name, row := range map[string]string{
		"value is text":    infoTable("N/A", "7", "1"),
		"value is decimal": infoTable("5.5", "7", "1"),
		"amount is text":   infoTable("5", "NONE", "1"),
		"amount is empty":  infoTable("5", "", "1"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := fetchRows(t, row)
			wantKind(t, err, contracts.Permanent)
		})
	}
}
