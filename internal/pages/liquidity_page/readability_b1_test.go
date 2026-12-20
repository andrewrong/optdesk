package liquidity_page

import "testing"

// covers: A4
func TestB1TermsCarryNotes(t *testing.T) {
	t.Parallel()
	b1 := buildRich(t).set(t, "b1").Windows["2y"]
	if len(b1.Series) < 3 {
		t.Fatalf("b1 series = %+v", b1.Series)
	}
	for i, s := range b1.Series {
		ends := i == 0 || i == len(b1.Series)-1
		if ends {
			if s.Note != "" {
				t.Errorf("b1 %s is an end of the waterfall and has the note %q", s.Key, s.Note)
			}
			continue
		}
		if s.Note == "" {
			t.Errorf("b1 term %s has no note", s.Key)
		}
		if w, bad := bannedWord(s.Note); bad {
			t.Errorf("b1 term %s note %q holds the banned word %q", s.Key, s.Note, w)
		}
	}
	b, d := buildFixture(t)
	validate(t, b)
	for _, s := range d.chart(t, "q2", "b1", "2y").Series {
		if s.Key == "residual" && s.Label != "其他（残差）" {
			t.Errorf("residual label = %q, want 其他（残差）", s.Label)
		}
	}
}
