package home_page_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/home_page"
)

type todayItem struct {
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Href     string `json:"href"`
}

type todayRow struct {
	Text string `json:"text"`
	Href string `json:"href"`
}

type todayOut struct {
	SchemaVersion int `json:"schema_version"`
	Today         *struct {
		Title  string      `json:"title"`
		Text   string      `json:"text"`
		Items  []todayItem `json:"items"`
		Decide struct {
			Title    string     `json:"title"`
			Rows     []todayRow `json:"rows"`
			MoreText string     `json:"more_text"`
		} `json:"decide"`
	} `json:"today"`
	Overview struct {
		Gaps []struct{ Card, Text string } `json:"gaps"`
	} `json:"overview"`
}

const noticesDoc = `{"schema":"option_notices_page","schema_version":1,"accounts":[
 {"alias":"main","notices":[
  {"severity":"warn","title":"即将到期 Expiring soon","contract":"AAA 2026-12-18 50 P","expiry":"2026-12-18","facts":[]},
  {"severity":"act","title":"现金不足 Cash is short","contract":"WDC 2026-12-18 200 P","expiry":"2026-12-18","facts":[
   {"label":"币种 Currency","text":"USD"},
   {"label":"可用现金 Cash available","text":"$968.39"},
   {"label":"所需现金 Cash needed","text":"$20,000"},
   {"label":"剩余现金 Cash left","text":"-$19,031.61"}]},
  {"severity":"warn","title":"即将到期 Expiring soon","contract":"BBB 2026-12-19 60 P","expiry":"2026-12-19","facts":[]},
  {"severity":"info","title":"快照过期 Capture is stale","contract":"—","expiry":null,"facts":[]}
 ]}]}`

func structuresDoc(n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"symbol":"S%d","href":"/options/structures/s%d","kind_text":"先卖出看跌","expiry_text":"12-1%d"}`, i, i, i)
	}
	return `{"schema":"structures_list","schema_version":1,"groups":[{"title":"本周待决策","rows":[` +
		strings.Join(rows, ",") + `]},{"title":"其他","rows":[]}]}`
}

func composeToday(t *testing.T, in home_page.Input) todayOut {
	t.Helper()
	b, err := home_page.Compose(in, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	var out todayOut
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTodayItemsFromNotices(t *testing.T) {
	t.Parallel()
	// covers: A1
	in := input(t)
	in.Notices = []byte(noticesDoc)
	out := composeToday(t, in)
	if out.Today == nil {
		t.Fatal("no today")
	}
	if out.Today.Title != "今天要处理" {
		t.Errorf("title %q", out.Today.Title)
	}
	items := out.Today.Items
	if len(items) != 3 {
		t.Fatalf("items %+v, want 3 (the info notice is not listed)", items)
	}
	wantSev := []string{"act", "warn", "warn"}
	for i, it := range items {
		if it.Severity != wantSev[i] {
			t.Errorf("item %d severity %q, want %q", i, it.Severity, wantSev[i])
		}
		if it.Href != "/options/notices" || it.Text == "" || it.Title == "" {
			t.Errorf("item %d: %+v", i, it)
		}
	}
	want := "WDC 2026-12-18 200 P：所需现金 $20,000，可用 $968.39，缺 $19,031.61"
	if items[0].Text != want {
		t.Errorf("act text %q, want %q", items[0].Text, want)
	}
	if !strings.Contains(items[1].Text, "AAA") || !strings.Contains(items[2].Text, "BBB") {
		t.Errorf("warn order: %q, %q", items[1].Text, items[2].Text)
	}
}

func TestTodayDecideCapped(t *testing.T) {
	t.Parallel()
	// covers: A2
	in := input(t)
	in.Structures = []byte(structuresDoc(5))
	out := composeToday(t, in)
	if out.Today == nil {
		t.Fatal("no today")
	}
	d := out.Today.Decide
	if d.Title != "本周待决策" || len(d.Rows) != 3 {
		t.Fatalf("decide %+v", d)
	}
	if d.Rows[0].Text != "S0 先卖出看跌 12-10" || d.Rows[0].Href != "/options/structures/s0" {
		t.Errorf("row 0 %+v", d.Rows[0])
	}
	if d.MoreText != "还有 2 个，见结构页" {
		t.Errorf("more_text %q", d.MoreText)
	}
	in.Structures = []byte(structuresDoc(3))
	if m := composeToday(t, in).Today.Decide.MoreText; m != "" {
		t.Errorf("3 rows give more_text %q", m)
	}
}

func TestTodayMemberMissing(t *testing.T) {
	t.Parallel()
	// covers: A3
	in := input(t)
	in.NoticesErr = "boom"
	in.Structures = []byte(structuresDoc(1))
	out := composeToday(t, in)
	if out.SchemaVersion != 3 || out.Today == nil {
		t.Fatalf("version %d, today %v", out.SchemaVersion, out.Today)
	}
	if out.Today.Items == nil || len(out.Today.Items) != 0 {
		t.Errorf("items %+v, want empty", out.Today.Items)
	}
	if len(out.Today.Decide.Rows) != 1 {
		t.Errorf("decide rows %+v", out.Today.Decide.Rows)
	}
	found := false
	for _, g := range out.Overview.Gaps {
		found = found || strings.Contains(g.Text, "提醒")
	}
	if !found {
		t.Errorf("no gap about notices: %+v", out.Overview.Gaps)
	}
}

func TestTodayNothingToDo(t *testing.T) {
	t.Parallel()
	out := composeToday(t, input(t))
	if out.Today == nil || len(out.Today.Items) != 0 || out.Today.Text != "今天没有要处理的事" {
		t.Errorf("today %+v", out.Today)
	}
}
