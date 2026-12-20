package liquidity_page

import (
	"encoding/json"
	"slices"
	"testing"
)

// richChart reads the fields of one window that the readability change added to the contract.
type richChart struct {
	Series []struct {
		Key  string `json:"key"`
		Note string `json:"note"`
	} `json:"series"`
	Bands []struct {
		From  float64 `json:"from"`
		To    float64 `json:"to"`
		Label string  `json:"label"`
		Kind  string  `json:"kind"`
	} `json:"bands"`
	Markers []struct {
		Day    string  `json:"day"`
		Value  float64 `json:"value"`
		Kind   string  `json:"kind"`
		Series string  `json:"series"`
		Text   string  `json:"text"`
	} `json:"markers"`
	RefLines []struct {
		Value float64 `json:"value"`
		Label string  `json:"label"`
	} `json:"ref_lines"`
	Shade []shadeDoc `json:"shade_days"`
	Gaps  []struct {
		From  string `json:"from"`
		To    string `json:"to"`
		Label string `json:"label"`
	} `json:"gaps"`
	Summary string `json:"summary"`
}

type richSet struct {
	ID            string               `json:"id"`
	Title         string               `json:"title"`
	Shape         string               `json:"shape"`
	DefaultWindow string               `json:"default_window"`
	Windows       map[string]richChart `json:"windows"`
}

type richPage struct {
	Questions []struct {
		ID      string    `json:"id"`
		Summary string    `json:"summary"`
		Charts  []richSet `json:"charts"`
	} `json:"questions"`
}

func (p richPage) set(t *testing.T, id string) richSet {
	t.Helper()
	for _, q := range p.Questions {
		for _, c := range q.Charts {
			if c.ID == id {
				return c
			}
		}
	}
	t.Fatalf("no chart %s", id)
	return richSet{}
}

func (p richPage) summary(q string) string {
	for _, x := range p.Questions {
		if x.ID == q {
			return x.Summary
		}
	}
	return ""
}

func buildRich(t *testing.T) richPage {
	t.Helper()
	b, _ := buildFixture(t)
	var p richPage
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

var allWindows = []string{"1y", "2y", "5y", "all"}

// covers: A1
func TestA1SeparatesReserveAndRepoMarkers(t *testing.T) {
	t.Parallel()
	a1 := buildRich(t).set(t, "a1")
	if a1.Shape != "line" {
		t.Fatalf("a1 shape = %q, want line", a1.Shape)
	}
	for _, w := range allWindows {
		c := a1.Windows[w]
		keys := []string{}
		for _, s := range c.Series {
			keys = append(keys, s.Key)
		}
		if !slices.Equal(keys, []string{"reserves", "rrp"}) {
			t.Fatalf("a1 %s series = %v", w, keys)
		}
		got := map[string]bool{}
		for _, m := range c.Markers {
			if m.Series == "" || m.Series == "rrp" {
				got[m.Series+"/"+m.Kind] = true
			}
		}
		for _, want := range []string{"/high", "/now", "rrp/high", "rrp/now"} {
			if !got[want] {
				t.Errorf("a1 %s markers lack %s: %+v", w, want, c.Markers)
			}
		}
	}
}
