package option_candidates_page

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// distView and hiddenView are the new JSON properties, read from the page text so this file compiles before they exist.
type distView struct {
	ThresholdPct string `json:"threshold_pct"`
	Reason       string `json:"reason"`
	Hidden       int    `json:"hidden"`
	Text         string `json:"text"`
}

type hiddenView struct {
	Count int    `json:"count"`
	Text  string `json:"text"`
}

type distTiers struct {
	PutHidden *hiddenView `json:"put_hidden"`
	Companies []struct {
		PutDistance *distView `json:"put_distance"`
	} `json:"companies"`
}

func distOf(t *testing.T, v *tiersView) distTiers {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var d distTiers
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// withRule turns the owner's default rule on (the test config switches it off).
func withRule(c Config) Config {
	c.PutDistance = PutDistanceRules{}
	return c
}

// fitsAll judges every row of the input as fits, the whole input being one company.
func fitsAll(company string) *fakeTierer {
	return &fakeTierer{fn: func(in optiontierapi.Input) optiontierapi.Result {
		vs := make([]optiontierapi.Verdict, len(in.Rows))
		for i, r := range in.Rows {
			vs[i] = fitsVerdict(r.Key)
		}
		res := resultOf(vs...)
		res.Companies = []optiontierapi.CompanyCount{{Company: company, Fits: len(vs)}}
		return res
	}}
}

// usPuts are the stored puts of company 7 with the given spot and buy price, one per strike.
func usPuts(spot, buy string, strikes ...string) []store.Candidate {
	rows := make([]store.Candidate, len(strikes))
	for i, k := range strikes {
		rows[i] = tierPut(i+1, "ok", k, "0.42")
		rows[i].Spot, rows[i].BuyPrice = new(spot), new(buy)
	}
	return rows
}

// strikesOf are the strikes of every row of the tier view as plain digits and dots, in display order.
func strikesOf(v *tiersView) []string {
	var out []string
	for _, t := range v.Tiers {
		for _, r := range t.Rows {
			out = append(out, strings.Map(func(c rune) rune {
				if c == '.' || (c >= '0' && c <= '9') {
					return c
				}
				return -1
			}, r.Contract.Strike))
		}
	}
	return out
}

func sameStrikes(t *testing.T, v *tiersView, want ...string) {
	t.Helper()
	got := strikesOf(v)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("strikes shown = %v, want %v", got, want)
	}
}

// covers: A1
func TestPutDistanceFilterUS10(t *testing.T) {
	t.Parallel()
	// spot 100 is above 1.1 x buy 80 = 88: only strikes <= 90.00 stay.
	rows := usPuts("100", "80", "95.00", "91.00", "90.00", "85.00")
	v := buildTiersOf(t, withRule(tierConfig(rows, fitsAll("7"))))
	sameStrikes(t, v, "90.00", "85.00")
}

// covers: A1
func TestPutDistanceNoBuyPriceIs10(t *testing.T) {
	t.Parallel()
	rows := usPuts("100", "80", "95.00", "90.00")
	for i := range rows {
		rows[i].BuyPrice = nil
	}
	v := buildTiersOf(t, withRule(tierConfig(rows, fitsAll("7"))))
	sameStrikes(t, v, "90.00")
}

// covers: A2
func TestPutDistanceFilterReasonablePrice5(t *testing.T) {
	t.Parallel()
	// spot 100 is within 1.1 x buy 95 = 104.5: strikes <= 95.00 stay.
	rows := usPuts("100", "95", "96.00", "95.00", "90.00")
	v := buildTiersOf(t, withRule(tierConfig(rows, fitsAll("7"))))
	sameStrikes(t, v, "95.00", "90.00")
	d := distOf(t, v).Companies[0].PutDistance
	if d == nil || d.ThresholdPct != "5" || d.Reason != "reasonable_price" || !strings.Contains(d.Text, "合理价") {
		t.Errorf("company put_distance = %+v, want 5%% with the reasonable price reason", d)
	}
}

// covers: A2
func TestPutDistanceBelowBuyLineIs5(t *testing.T) {
	t.Parallel()
	rows := usPuts("100", "120", "96.00", "95.00")
	v := buildTiersOf(t, withRule(tierConfig(rows, fitsAll("7"))))
	sameStrikes(t, v, "95.00")
}

// jpPuts is a page of the yen rows of company 21 with spot 3100 and the given strikes.
func jpPuts(t *testing.T, strikes ...string) Config {
	t.Helper()
	c, cur := jpConfig(t, 0)
	base := cur.rows[jpDay+"/short_put/JPY"][0]
	rows := make([]candidatecur.Row, len(strikes))
	for i, k := range strikes {
		rows[i] = base
		rows[i].InstrumentID, rows[i].Strike, rows[i].Spot, rows[i].BuyPrice = i, k, new("3100"), new("2950")
	}
	cur.rows[jpDay+"/short_put/JPY"] = rows
	c.Tiers = fitsAll("21")
	return withRule(c)
}

// covers: A3
func TestPutDistanceFilterJP5(t *testing.T) {
	t.Parallel()
	// 3100 x 0.95 = 2945.
	p, _ := buildJP(t, jpPuts(t, "2950", "2945", "2900"))
	sameStrikes(t, p.TiersJPY, "2945", "2900")
	d := distOf(t, p.TiersJPY).Companies[0].PutDistance
	if d == nil || d.ThresholdPct != "5" || d.Reason != "jp" {
		t.Errorf("company put_distance = %+v, want 5%% for the yen group", d)
	}
}

// covers: A4
func TestPutDistanceHiddenCounts(t *testing.T) {
	t.Parallel()
	rows := usPuts("100", "80", "95.00", "91.00", "90.00", "85.00")
	v := buildTiersOf(t, withRule(tierConfig(rows, fitsAll("7"))))
	dv := distOf(t, v)
	d := dv.Companies[0].PutDistance
	if d == nil || d.Hidden != 2 || d.ThresholdPct != "10" || d.Text != "离现价不足 10% 已隐藏 2 个" {
		t.Errorf("company put_distance = %+v, want 2 hidden at 10%%", d)
	}
	g := dv.PutHidden
	if g == nil || g.Count != 2 || g.Text != "离现价不足 10% 已隐藏 2 个" {
		t.Errorf("group put_hidden = %+v, want 2 hidden at 10%%", g)
	}
	p, _ := buildJP(t, jpPuts(t, "2950", "2900"))
	if g := distOf(t, p.TiersJPY).PutHidden; g == nil || g.Count != 1 || g.Text != "离现价不足 5% 已隐藏 1 个" {
		t.Errorf("yen group put_hidden = %+v, want 1 hidden at 5%%", g)
	}
}

// covers: A5
func TestDefaultTabByMarketTime(t *testing.T) {
	t.Parallel()
	tokyo := time.FixedZone("JST", 9*3600)
	cases := []struct {
		name string
		at   time.Time
		jp   bool
		want string
	}{
		{"monday 15:29", time.Date(2026, 11, 16, 15, 29, 0, 0, tokyo), true, "short_put:JPY"},
		{"monday 09:10", time.Date(2026, 11, 16, 9, 10, 0, 0, tokyo), true, "short_put:JPY"},
		{"monday 15:30", time.Date(2026, 11, 16, 15, 30, 0, 0, tokyo), true, "short_put"},
		{"monday evening", time.Date(2026, 11, 16, 22, 0, 0, 0, tokyo), true, "short_put"},
		{"saturday morning", time.Date(2026, 11, 14, 9, 0, 0, 0, tokyo), true, "short_put"},
		{"no yen group", time.Date(2026, 11, 16, 9, 10, 0, 0, tokyo), false, "short_put"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _ := jpConfig(t)
			if !tc.jp {
				c.CandCur = nil
			}
			c.Zone = tokyo
			b, err := Build(context.Background(), c, nil, usDay, tc.at)
			if err != nil {
				t.Fatal(err)
			}
			var p struct {
				DefaultTab string `json:"default_tab"`
			}
			if err := json.Unmarshal(b, &p); err != nil {
				t.Fatal(err)
			}
			if p.DefaultTab != tc.want {
				t.Errorf("default_tab = %q, want %q", p.DefaultTab, tc.want)
			}
		})
	}
}
