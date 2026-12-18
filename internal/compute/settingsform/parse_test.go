package settingsform

import (
	"reflect"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/settingsapi"
)

var shown = []int64{1, 2, 3}

func cur() settingsapi.FormState {
	return settingsapi.FormState{
		Params:     map[string]string{"short_put.us.min_dte": "21", "short_put.us.max_spread": "0.1"},
		Exclusions: map[int64]bool{2: true},
	}
}

func TestParseOnlyDifferingFields(t *testing.T) {
	t.Parallel()
	got, err := newForm().Parse(map[string][]string{
		"param.short_put.us.min_dte":    {"21"},
		"param.short_put.us.max_spread": {"0.20"},
		"row":                           {"1", "2", "3"},
		"excluded":                      {"2", "3"},
		"confirm":                       {"1"},
		"expires":                       {"1"},
	}, shown, cur())
	if err != nil {
		t.Fatal(err)
	}
	want := settingsapi.FormChange{
		Params:     []settingsapi.FormField{{Key: "short_put.us.max_spread", Text: "0.2"}},
		Exclusions: map[int64]bool{3: true},
		Confirm:    true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	none, err := newForm().Parse(map[string][]string{"param.short_put.us.min_dte": {" 21 "}, "row": {"1", "2"}, "excluded": {"2"}}, shown, cur())
	if err != nil || len(none.Params) != 0 || len(none.Exclusions) != 0 || none.Confirm {
		t.Fatalf("untouched form changed %+v err %v", none, err)
	}
}

func TestParseRefusesUnknownKey(t *testing.T) {
	t.Parallel()
	_, err := newForm().Parse(map[string][]string{"param.nope": {"1"}}, shown, cur())
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("unknown key: %v", err)
	}
	_, err = newForm().Parse(map[string][]string{"param.short_put.us.min_dte": {"abc"}}, shown, cur())
	if err == nil || !strings.Contains(err.Error(), "short_put.us.min_dte") {
		t.Fatalf("bad value should name the key: %v", err)
	}
}

func TestParseRefusesUnshownInstrument(t *testing.T) {
	t.Parallel()
	for _, v := range []map[string][]string{
		{"row": {"9"}},
		{"row": {"1"}, "excluded": {"9"}},
		{"row": {"x"}},
		{"excluded": {"1.5"}},
	} {
		if _, err := newForm().Parse(v, shown, cur()); err == nil {
			t.Errorf("%v accepted", v)
		}
	}
}

func TestParseUncheckedSwitchMeansIncluded(t *testing.T) {
	t.Parallel()
	got, err := newForm().Parse(map[string][]string{"row": {"1", "2"}}, shown, cur())
	if err != nil {
		t.Fatal(err)
	}
	if want := (map[int64]bool{2: false}); !reflect.DeepEqual(got.Exclusions, want) {
		t.Fatalf("got %v want %v", got.Exclusions, want)
	}
}

func TestParseEmptyIsReset(t *testing.T) {
	t.Parallel()
	got, err := newForm().Parse(map[string][]string{"param.short_put.us.min_dte": {""}, "param.short_put.us.max_spread": {"  "}}, shown, cur())
	if err != nil {
		t.Fatal(err)
	}
	want := []settingsapi.FormField{{Key: "short_put.us.min_dte", Text: ""}, {Key: "short_put.us.max_spread", Text: ""}}
	if !reflect.DeepEqual(got.Params, want) {
		t.Fatalf("got %+v want %+v", got.Params, want)
	}
}

func TestParseNamesFirstUnknownKeyInOrder(t *testing.T) {
	t.Parallel()
	for range 20 {
		_, err := newForm().Parse(map[string][]string{"param.zzz": {"1"}, "param.aaa": {"1"}, "param.mmm": {"1"}}, shown, cur())
		if err == nil || !strings.Contains(err.Error(), "aaa") {
			t.Fatalf("first unknown key not named: %v", err)
		}
	}
}

func scopedForm(posted map[string]string, stored map[string]string) error {
	v := map[string][]string{}
	for k, s := range posted {
		v["param."+k] = []string{s}
	}
	_, err := newForm().Parse(v, shown, settingsapi.FormState{Params: stored})
	return err
}

// covers: A2
func TestParseRejectsMinAboveMax(t *testing.T) {
	t.Parallel()
	err := scopedForm(map[string]string{"short_put.us.min_dte": "40", "short_put.us.max_dte": "30"}, nil)
	if err == nil || !strings.Contains(err.Error(), "short_put.us.min_dte") {
		t.Fatalf("err = %v", err)
	}
	// against the stored value of the other key, and another field changing alongside
	err = scopedForm(map[string]string{"short_put.us.min_dte": "44", "short_put.us.max_spread": "0.2"}, map[string]string{"short_put.us.max_dte": "40"})
	if err == nil || !strings.Contains(err.Error(), "short_put.us.min_dte") {
		t.Fatalf("stored err = %v", err)
	}
	if err := scopedForm(map[string]string{"short_put.us.min_dte": "20", "short_put.us.max_dte": "30"}, nil); err != nil {
		t.Fatalf("valid refused: %v", err)
	}
}

// covers: A3
func TestParseRejectsNarrowJPWindow(t *testing.T) {
	t.Parallel()
	err := scopedForm(map[string]string{"short_put.jp.min_dte": "30", "short_put.jp.max_dte": "64"}, nil)
	if err == nil || !strings.Contains(err.Error(), "short_put.jp.max_dte") {
		t.Fatalf("err = %v", err)
	}
	if err := scopedForm(map[string]string{"short_put.jp.min_dte": "30", "short_put.jp.max_dte": "65"}, nil); err != nil {
		t.Fatalf("35 days refused: %v", err)
	}
}
