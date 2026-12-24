package masterroster

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// covers: A1
func TestRosterSixteenManagers(t *testing.T) {
	t.Parallel()
	got, err := Roster()
	if err != nil {
		t.Fatal(err)
	}
	one := func(slug, firm, zh, group, cik, match string) Manager {
		return Manager{Slug: slug, Firm: firm, NameZH: zh, StyleGroup: group, Chain: []Link{{CIK: cik, NameMatch: match}}}
	}
	want := []Manager{
		one("berkshire", "Berkshire Hathaway", "巴菲特", "价值", "1067983", "BERKSHIRE"),
		one("markel", "Markel Group", "盖纳", "价值", "1096343", "MARKEL"),
		one("baupost", "Baupost Group", "克拉曼", "价值", "1061768", "BAUPOST"),
		one("abrams", "Abrams Capital Management", "艾布拉姆斯", "价值", "1358706", "ABRAMS"),
		one("himalaya", "Himalaya Capital Management", "李录", "价值", "1709323", "HIMALAYA"),
		one("tci", "TCI Fund Management", "霍恩", "质量复利", "1647251", "TCI"),
		one("akre", "Akre Capital Management", "阿克雷", "质量复利", "1112520", "AKRE"),
		one("fundsmith", "Fundsmith", "特里·史密斯", "质量复利", "1569205", "FUNDSMITH"),
		one("valley-forge", "Valley Forge Capital Management", "坎特萨里亚", "质量复利", "1697868", "VALLEY FORGE"),
		one("dorsey", "Dorsey Asset Management", "多尔西", "质量复利", "1671657", "DORSEY"),
		{Slug: "pershing", Firm: "Pershing Square", NameZH: "阿克曼", StyleGroup: "集中主动",
			Chain: []Link{
				{CIK: "1336528", To: "2026-03-31", NameMatch: "PERSHING"},
				{CIK: "2026053", From: "2026-06-30", NameMatch: "PERSHING"},
			},
			ExcludedCUSIPs: []string{"71531U102", "71531T105"}},
		one("coatue", "Coatue Management", "拉丰", "成长科技", "1135730", "COATUE"),
		one("altimeter", "Altimeter Capital Management", "格斯特纳", "成长科技", "1541617", "ALTIMETER"),
		one("duquesne", "Duquesne Family Office", "德鲁肯米勒", "宏观", "1536411", "DUQUESNE"),
		one("appaloosa", "Appaloosa", "泰珀", "宏观", "1656456", "APPALOOSA"),
		{Slug: "oaktree", Firm: "Oaktree Capital Management", NameZH: "马克斯", StyleGroup: "周期逆向",
			Chain: []Link{
				{CIK: "949509", To: "2026-06-30", NameMatch: "OAKTREE"},
				{CIK: "1001085", From: "2026-09-30", NameMatch: "BROOKFIELD", ManagerPrefix: "Oaktree"},
			},
			ExcludedCUSIPs: []string{"67401P405"}},
	}
	if len(got) != 16 || len(want) != 16 {
		t.Fatalf("%d managers, want 16", len(got))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("manager %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// covers: A2
func TestRosterRejectsBadEntries(t *testing.T) {
	t.Parallel()
	entry := func(slug string, chain ...string) string {
		out := "[[manager]]\nslug = \"" + slug + "\"\nfirm = \"f\"\nname_zh = \"n\"\nstyle_group = \"g\"\n"
		for _, c := range chain {
			out += "[[manager.chain]]\n" + c + "\nname_match = \"M\"\n"
		}
		return out
	}
	ok := func(i int) string { return entry(fmt.Sprintf("m%02d", i), fmt.Sprintf("cik = \"%d\"", 100+i)) }
	// sixteen is a valid list of 16 with the last entry replaced by last.
	sixteen := func(last string) string {
		out := ""
		for i := range 15 {
			out += ok(i)
		}
		return out + last
	}
	if _, err := Parse([]byte(sixteen(ok(15)))); err != nil {
		t.Fatalf("the valid list is refused: %v", err)
	}
	for name, tc := range map[string]struct{ data, names string }{
		"duplicate slug": {sixteen(entry("m03", `cik = "999"`)), "m03"},
		"no cik":         {sixteen(entry("bad", `cik = ""`)), "bad"},
		"cik letters":    {sixteen(entry("bad", `cik = "12a"`)), "bad"},
		"cik too long":   {sixteen(entry("bad", `cik = "12345678901"`)), "bad"},
		"no chain":       {sixteen(entry("bad")), "bad"},
		"bad day":        {sixteen(entry("bad", "cik = \"1\"\nfrom = \"2026-13-01\"")), "bad"},
		"reversed":       {sixteen(entry("bad", "cik = \"1\"\nfrom = \"2026-06-30\"\nto = \"2026-03-31\"")), "bad"},
		"overlap":        {sixteen(entry("bad", "cik = \"1\"\nto = \"2026-06-30\"", "cik = \"2\"\nfrom = \"2026-06-30\"")), "bad"},
		"both open":      {sixteen(entry("bad", `cik = "1"`, `cik = "2"`)), "bad"},
		"no name_match":  {sixteen(strings.Replace(entry("bad", `cik = "1"`), `"M"`, `""`, 1)), "bad"},
		"no slug":        {sixteen(entry("", `cik = "1"`)), "manager 16"},
		"fifteen":        {sixteen(""), "15"},
	} {
		_, err := Parse([]byte(tc.data))
		if err == nil || !strings.Contains(err.Error(), tc.names) {
			t.Errorf("%s: error %v, want one naming %q", name, err, tc.names)
		}
	}
}
